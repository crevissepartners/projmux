//! Bounded exchanges with the process host, one connection each.

use crate::identity::{peer, Process};
use std::io::{ErrorKind, Read, Write};
use std::net::Shutdown;
use std::os::fd::{AsRawFd, RawFd};
use std::os::unix::net::UnixStream;
use std::time::{Duration, Instant};

pub const DEADLINE: Duration = Duration::from_secs(5);
pub const MAX_FRAME: usize = 64 << 10;

/// A request the host has, and the part of its answer that arrived.
pub struct Exchange {
    stream: UnixStream,
    answer: Vec<u8>,
    since: Instant,
}

pub enum Outcome {
    Waiting,
    Answered(Vec<u8>),
    /// The time was up before the answer was whole.
    Unanswered,
    Failed,
}

impl Exchange {
    /// Sends a request to the host. The connection is made and the request is
    /// in its buffer before this returns, so the host sees requests in the
    /// order in which this was called.
    pub fn begin(boot: &str, socket: &str, host: &Process, request: &[u8]) -> Option<Exchange> {
        let mut stream = connect(socket)?;
        if peer(boot, &stream)?.0 != *host {
            return None;
        }
        stream.write_all(request).ok()?;
        stream.shutdown(Shutdown::Write).ok()?;
        Some(Exchange { stream, answer: Vec::new(), since: Instant::now() })
    }

    pub fn fd(&self) -> RawFd {
        self.stream.as_raw_fd()
    }

    pub fn read(&mut self) -> Outcome {
        match read_to_end(&mut self.stream, &mut self.answer) {
            Progress::Ended => Outcome::Answered(std::mem::take(&mut self.answer)),
            Progress::Failed => Outcome::Failed,
            Progress::Waiting if self.since.elapsed() >= DEADLINE => Outcome::Unanswered,
            Progress::Waiting => Outcome::Waiting,
        }
    }
}

/// A connection that never blocks. A host with a full backlog fails it.
fn connect(path: &str) -> Option<UnixStream> {
    // SAFETY: the descriptor is new and owned by the stream at once. address is
    // zeroed, and path fits before its final zero byte.
    unsafe {
        let fd = libc::socket(libc::AF_UNIX, libc::SOCK_STREAM | libc::SOCK_NONBLOCK | libc::SOCK_CLOEXEC, 0);
        if fd < 0 {
            return None;
        }
        let stream = <UnixStream as std::os::fd::FromRawFd>::from_raw_fd(fd);
        let mut address: libc::sockaddr_un = std::mem::zeroed();
        address.sun_family = libc::AF_UNIX as libc::sa_family_t;
        if path.is_empty() || path.len() >= address.sun_path.len() || path.contains('\0') {
            return None;
        }
        for (to, from) in address.sun_path.iter_mut().zip(path.bytes()) {
            *to = from as libc::c_char;
        }
        let size = size_of::<libc::sockaddr_un>() as libc::socklen_t;
        (libc::connect(fd, (&raw const address).cast(), size) == 0).then_some(stream)
    }
}

pub enum Progress {
    Waiting,
    Ended,
    Failed,
}

/// Reads what has arrived of one frame that ends with the stream.
pub fn read_to_end(from: &mut impl Read, into: &mut Vec<u8>) -> Progress {
    let mut chunk = [0; 4 << 10];
    loop {
        match from.read(&mut chunk) {
            Ok(0) => return Progress::Ended,
            Ok(n) if into.len() + n > MAX_FRAME => return Progress::Failed,
            Ok(n) => into.extend_from_slice(&chunk[..n]),
            Err(error) if error.kind() == ErrorKind::Interrupted => {}
            Err(error) if error.kind() == ErrorKind::WouldBlock => return Progress::Waiting,
            Err(_) => return Progress::Failed,
        }
    }
}
