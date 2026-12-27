//! The start message: everything this program knows about its registration.

use crate::identity::{Process, Socket};
use serde_json::Value;
use std::collections::HashMap;
use std::fs::File;
use std::io::Read;
use std::os::fd::OwnedFd;

pub struct Start {
    /// Belongs to projmux and holds a token. It goes back over pipes, unread.
    pub handoff: String,
    pub provider: Process,
    pub sockets: Vec<Socket>,
    pub host: Host,
    direct: Vec<Direct>,
    refusals: HashMap<String, String>,
}

pub struct Host {
    pub socket: String,
    pub process: Process,
    pub lookup: String,
    /// The bytes the host answers the lookup with while nothing changed.
    pub answer: String,
}

struct Direct {
    request: String,
    parent: i64,
    answer: String,
}

impl Start {
    pub fn read(pipe: OwnedFd) -> Option<Start> {
        let mut text = String::new();
        File::from(pipe).read_to_string(&mut text).ok()?;
        Start::parse(&text)
    }

    pub fn parse(text: &str) -> Option<Start> {
        let value: Value = serde_json::from_str(text).ok()?;
        let text = |value: &Value| value.as_str().map(str::to_string);
        let host = &value["host"];
        Some(Start {
            handoff: text(&value["handoff"])?,
            provider: Process::from_json(&value["provider"])?,
            sockets: value["sockets"].as_array()?.iter().map(Socket::from_json).collect::<Option<_>>()?,
            host: Host {
                socket: text(&host["socket"])?,
                process: Process::from_json(&host["process"])?,
                lookup: text(&host["lookup"])?,
                answer: text(&host["answer"])?,
            },
            direct: value["direct"]
                .as_array()?
                .iter()
                .map(|direct| {
                    Some(Direct {
                        request: text(&direct["request"])?,
                        parent: direct["parent"].as_i64().unwrap_or(0),
                        answer: text(&direct["answer"])?,
                    })
                })
                .collect::<Option<_>>()?,
            refusals: value["refusals"]
                .as_object()?
                .iter()
                .map(|(operation, answer)| Some((operation.clone(), text(answer)?)))
                .collect::<Option<_>>()?,
        })
    }

    /// The answer to a request that is exactly one of the known ones.
    pub fn direct(&self, request: &[u8], parent: i64) -> Option<&str> {
        self.direct
            .iter()
            .find(|known| known.request.as_bytes() == request && (known.parent == 0 || known.parent == parent))
            .map(|known| known.answer.as_str())
    }

    /// The answer that says nothing was done, so asking again is safe.
    pub fn refusal(&self, operation: &str) -> &str {
        self.refusals.get(operation).or_else(|| self.refusals.get("")).map_or("", String::as_str)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn message() -> Value {
        let process = json!({"pid": 7, "ownerUID": 1000, "start": "linux:boot:42"});
        json!({
            "handoff": "opaque", "provider": process,
            "sockets": [{"path": "/run/a", "device": 1, "inode": 2, "owner": 1000, "mode": 49536}],
            "host": {"socket": "/run/h", "process": process, "lookup": "L\n", "answer": "A\n"},
            "direct": [{"request": "probe\n", "answer": "ready\n"}, {"request": "prompt\n", "parent": 7, "answer": "closed\n"}],
            "refusals": {"": "refused\n", "explicit-reply": "reply-refused\n"},
        })
    }

    #[test]
    fn answers_only_the_exact_requests() {
        let start = Start::parse(&message().to_string()).unwrap();
        assert_eq!(start.direct(b"probe\n", 1), Some("ready\n"));
        assert_eq!(start.direct(b"probe \n", 1), None);
        assert_eq!(start.direct(b"prompt\n", 7), Some("closed\n"));
        assert_eq!(start.direct(b"prompt\n", 8), None);
        assert_eq!(start.refusal("explicit-reply"), "reply-refused\n");
        assert_eq!(start.refusal("submit"), "refused\n");
    }

    #[test]
    fn refuses_an_incomplete_message() {
        for member in ["handoff", "provider", "sockets", "host", "direct", "refusals"] {
            let mut message = message();
            message.as_object_mut().unwrap().remove(member);
            assert!(Start::parse(&message.to_string()).is_none(), "{member}");
        }
        assert!(Start::parse("{").is_none());
    }
}
