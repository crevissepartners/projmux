//! Holds the sockets of one registered Claude Agent while it is idle.
//!
//! projmux's endpoint helper becomes this program, so the pid the registration
//! names stays the same. It compares what it was told with what it sees and
//! answers only what cannot have changed. Everything else goes to a projmux
//! worker, which judges it. When a worker finds the registration over, this
//! program becomes projmux again to clear it.
//!
//! internal/app/claude_idle_helper.go in projmux writes the start message, and
//! internal/app/claude_relay.go describes the frames.

mod holder;
mod host;
mod identity;
mod start;
mod worker;

use std::os::fd::{FromRawFd, OwnedFd, RawFd};
use std::process::ExitCode;

/// Of the arguments, the start message and the frames together.
const VERSION: &str = "1";

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().collect();
    let words: Vec<&str> = args.iter().map(String::as_str).collect();
    match words[..] {
        [_, "check"] => {
            println!("projmux-idle-helper {VERSION}");
            ExitCode::SUCCESS
        }
        // The first words are those of the helper it replaced: ps and projmux's
        // own process census read them.
        [projmux, "internal", "claude-endpoint-helper", "serve", VERSION, start, lease, coordination, image] => {
            let fds = [start, lease, coordination, image].map(inherited);
            let [Some(start), Some(lease), Some(coordination), Some(image)] = fds else {
                return ExitCode::from(2);
            };
            // It was started through a descriptor, whose number ps would show.
            // SAFETY: the name is a nul-terminated literal that is only read.
            unsafe { libc::prctl(libc::PR_SET_NAME, c"projmux-idle-helper".as_ptr()) };
            match start::Start::read(start) {
                Some(start) => {
                    holder::Holder::new(start, projmux, lease.into(), coordination.into(), image).serve();
                    ExitCode::SUCCESS
                }
                None => ExitCode::from(2),
            }
        }
        _ => ExitCode::from(2),
    }
}

/// Takes one descriptor over. No child inherits it.
fn inherited(word: &str) -> Option<OwnedFd> {
    let fd: RawFd = word.parse().ok().filter(|fd| *fd > 2)?;
    // SAFETY: fcntl only reads and sets this descriptor's flag, and fails when
    // it is not open. The caller passed each number once and for this program.
    unsafe {
        if libc::fcntl(fd, libc::F_SETFD, libc::FD_CLOEXEC) != 0 {
            return None;
        }
        Some(OwnedFd::from_raw_fd(fd))
    }
}
