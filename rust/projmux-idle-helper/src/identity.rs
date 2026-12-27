//! The kernel's facts, in the exact spelling projmux compares.

use serde_json::{json, Value};
use std::fs;
use std::os::fd::AsRawFd;
use std::os::unix::fs::MetadataExt;
use std::os::unix::net::UnixStream;

#[derive(Clone, PartialEq, Debug)]
pub struct Process {
    pub pid: i64,
    pub owner: u32,
    pub start: String,
}

impl Process {
    pub fn from_json(value: &Value) -> Option<Process> {
        Some(Process {
            pid: value["pid"].as_i64()?,
            owner: value["ownerUID"].as_u64()?.try_into().ok()?,
            start: value["start"].as_str()?.to_string(),
        })
    }

    pub fn to_json(&self) -> Value {
        json!({"pid": self.pid, "ownerUID": self.owner, "start": self.start})
    }
}

/// This boot's id, the first part of every process start.
pub fn boot_id() -> Option<String> {
    let id = fs::read_to_string("/proc/sys/kernel/random/boot_id").ok()?;
    Some(id.trim().to_string()).filter(|id| !id.is_empty())
}

/// A live process and its parent, or None when it is gone, a zombie, or changed
/// while it was read.
pub fn process(boot: &str, pid: i64) -> Option<(Process, i64)> {
    let first = stat(pid)?;
    let owner = effective_uid(pid)?;
    if stat(pid)? != first || effective_uid(pid)? != owner || stat(pid)? != first {
        return None;
    }
    let (ticks, parent) = first;
    Some((Process { pid, owner, start: format!("linux:{boot}:{ticks}") }, parent))
}

/// Start time and parent.
fn stat(pid: i64) -> Option<(u64, i64)> {
    let text = fs::read(format!("/proc/{pid}/stat")).ok()?;
    // The name before the last parenthesis may hold anything.
    let rest = &text[text.iter().rposition(|c| *c == b')')? + 1..];
    let fields: Vec<&str> = std::str::from_utf8(rest).ok()?.split_whitespace().collect();
    if matches!(*fields.first()?, "Z" | "X") {
        return None;
    }
    Some((fields.get(19)?.parse().ok()?, fields.get(1)?.parse().ok()?))
}

fn effective_uid(pid: i64) -> Option<u32> {
    let text = fs::read(format!("/proc/{pid}/status")).ok()?;
    String::from_utf8_lossy(&text)
        .lines()
        .find_map(|line| line.strip_prefix("Uid:"))?
        .split_whitespace()
        .nth(1)?
        .parse()
        .ok()
}

/// The process at the other end of a connection.
pub fn peer(boot: &str, stream: &UnixStream) -> Option<(Process, i64)> {
    let mut credentials = libc::ucred { pid: 0, uid: 0, gid: 0 };
    let mut size = size_of::<libc::ucred>() as libc::socklen_t;
    // SAFETY: the kernel writes at most size bytes into credentials.
    let result = unsafe {
        libc::getsockopt(
            stream.as_raw_fd(),
            libc::SOL_SOCKET,
            libc::SO_PEERCRED,
            (&raw mut credentials).cast(),
            &raw mut size,
        )
    };
    if result != 0 {
        return None;
    }
    process(boot, credentials.pid.into()).filter(|(peer, _)| peer.owner == credentials.uid)
}

pub fn own_uid() -> u32 {
    // SAFETY: getuid has no precondition.
    unsafe { libc::getuid() }
}

/// A socket file as lstat saw it when the registration was handed over.
pub struct Socket {
    path: String,
    device: u64,
    inode: u64,
    owner: u32,
    mode: u32,
}

impl Socket {
    pub fn from_json(value: &Value) -> Option<Socket> {
        Some(Socket {
            path: value["path"].as_str()?.to_string(),
            device: value["device"].as_u64()?,
            inode: value["inode"].as_u64()?,
            owner: value["owner"].as_u64()?.try_into().ok()?,
            mode: value["mode"].as_u64()?.try_into().ok()?,
        })
    }

    pub fn unchanged(&self) -> bool {
        fs::symlink_metadata(&self.path).is_ok_and(|now| {
            now.dev() == self.device && now.ino() == self.inode && now.uid() == self.owner && now.mode() == self.mode
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_this_process_and_no_absent_one() {
        let boot = boot_id().unwrap();
        let pid = std::process::id().into();
        let (own, parent) = process(&boot, pid).unwrap();
        assert_eq!(parent, i64::from(std::os::unix::process::parent_id()));
        assert_eq!(own.owner, own_uid());
        assert_eq!(Process::from_json(&own.to_json()), Some(own));
        assert!(process(&boot, i64::from(i32::MAX)).is_none());
    }

    #[test]
    fn a_connection_names_its_peer() {
        let (one, _other) = UnixStream::pair().unwrap();
        assert_eq!(peer("boot", &one).unwrap().0.pid, i64::from(std::process::id()));
    }
}
