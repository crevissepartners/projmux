//! One projmux worker process and the frames to and from it.

use serde_json::Value;
use std::io::{ErrorKind, Read, Write};
use std::os::fd::{AsRawFd, OwnedFd, RawFd};
use std::os::unix::process::CommandExt;
use std::process::{Child, ChildStdin, ChildStdout, Command, Stdio};
use std::time::{Duration, Instant};

/// A worker that is not ready by then is ended, while the callers that wait for
/// it can still be told that nothing was done: they wait 5s.
const READY_DEADLINE: Duration = Duration::from_secs(2);
const RETIRE_DEADLINE: Duration = Duration::from_secs(1);

pub struct Worker {
    child: Child,
    input: Option<ChildStdin>,
    output: ChildStdout,
    unsent: Vec<u8>,
    unread: Vec<u8>,
    started: Instant,
    pub ready: bool,
    retired: Option<Instant>,
}

/// This projmux, by the descriptor of its image, so that a later install cannot
/// change which projmux a hand-off goes back to.
pub fn projmux(name: &str, image: &OwnedFd, route: &str) -> Command {
    let mut command = Command::new(format!("/proc/self/fd/{}", image.as_raw_fd()));
    command.arg0(name).args(["internal", route]).stderr(Stdio::null());
    command
}

impl Worker {
    pub fn start(name: &str, image: &OwnedFd) -> Option<Worker> {
        let mut command = projmux(name, image, "claude-endpoint-worker");
        command.stdin(Stdio::piped()).stdout(Stdio::piped());
        // SAFETY: prctl is async-signal-safe. This program has one thread, so
        // the worker is ended exactly when the program is.
        unsafe {
            command.pre_exec(|| {
                libc::prctl(libc::PR_SET_PDEATHSIG, libc::SIGKILL);
                Ok(())
            });
        }
        let mut child = command.spawn().ok()?;
        let input = child.stdin.take()?;
        let output = child.stdout.take()?;
        for fd in [input.as_raw_fd(), output.as_raw_fd()] {
            // SAFETY: both ends are this program's own pipes.
            unsafe { libc::fcntl(fd, libc::F_SETFL, libc::O_NONBLOCK) };
        }
        Some(Worker {
            child,
            input: Some(input),
            output,
            unsent: Vec::new(),
            unread: Vec::new(),
            started: Instant::now(),
            ready: false,
            retired: None,
        })
    }

    pub fn takes_requests(&self) -> bool {
        self.ready && self.retired.is_none()
    }

    pub fn is_retired(&self) -> bool {
        self.retired.is_some()
    }

    pub fn output(&self) -> RawFd {
        self.output.as_raw_fd()
    }

    /// The worker's input while something waits to be written to it.
    pub fn unsent_to(&self) -> Option<RawFd> {
        self.input.as_ref().filter(|_| !self.unsent.is_empty()).map(AsRawFd::as_raw_fd)
    }

    pub fn send(&mut self, frame: &Value) {
        self.unsent.extend_from_slice(frame.to_string().as_bytes());
        self.unsent.push(b'\n');
        self.flush();
    }

    /// A worker that no longer reads has ended, and its output says so.
    pub fn flush(&mut self) {
        let Some(input) = self.input.as_mut() else { return };
        while !self.unsent.is_empty() {
            match input.write(&self.unsent) {
                Ok(n) => drop(self.unsent.drain(..n)),
                Err(error) if error.kind() == ErrorKind::Interrupted => {}
                Err(error) if error.kind() == ErrorKind::WouldBlock => return,
                Err(_) => return self.unsent.clear(),
            }
        }
    }

    /// The whole frames that arrived, and whether the worker has ended.
    pub fn read(&mut self) -> (Vec<Value>, bool) {
        let mut ended = false;
        let mut chunk = [0; 4 << 10];
        loop {
            match self.output.read(&mut chunk) {
                Ok(0) => ended = true,
                Ok(n) => {
                    self.unread.extend_from_slice(&chunk[..n]);
                    continue;
                }
                Err(error) if error.kind() == ErrorKind::Interrupted => continue,
                Err(error) if error.kind() == ErrorKind::WouldBlock => {}
                Err(_) => ended = true,
            }
            break;
        }
        let whole = self.unread.iter().rposition(|c| *c == b'\n').map_or(0, |at| at + 1);
        let frames = self.unread.drain(..whole).collect::<Vec<u8>>();
        let frames = frames.split(|c| *c == b'\n').filter_map(|line| serde_json::from_slice(line).ok()).collect();
        (frames, ended)
    }

    /// Closing its input is how a worker is told to end.
    pub fn retire(&mut self) {
        self.input = None;
        self.retired = Some(Instant::now());
    }

    /// Ends a worker that is late, which its output then shows.
    pub fn end_if_late(&mut self) {
        let late = match self.retired {
            Some(at) => at.elapsed() >= RETIRE_DEADLINE,
            None => !self.ready && self.started.elapsed() >= READY_DEADLINE,
        };
        if late {
            let _ = self.child.kill();
        }
    }

    /// Reaps a worker whose output has ended, or ends it.
    pub fn end(mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}
