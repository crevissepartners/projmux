//! The loop that holds one registration.

use crate::host::{read_to_end, Exchange, Outcome, Progress, DEADLINE};
use crate::identity::{boot_id, own_uid, peer, process, Process};
use crate::start::Start;
use crate::worker::{projmux, Worker};
use serde_json::{json, Value};
use std::collections::{HashMap, VecDeque};
use std::io::{pipe, ErrorKind, Read, Write};
use std::os::fd::{AsRawFd, OwnedFd, RawFd};
use std::os::unix::net::{UnixListener, UnixStream};
use std::os::unix::process::CommandExt;
use std::time::{Duration, Instant};

/// How often an idle registration is compared, as projmux's own helper does.
const TICK: Duration = Duration::from_millis(100);
/// How long a worker that has nothing to do is kept for the next request.
const LINGER: Duration = Duration::from_secs(1);
/// Between two judgments nobody waits for, while no verdict settles it.
const JUDGE_AGAIN: Duration = Duration::from_secs(1);
const JUDGE_AGAIN_MAX: Duration = Duration::from_secs(10);
/// An answered lease connection stays open until its asker, who may look its
/// peer up first, closes it: at most this long, and this many at once.
const HOLD: Duration = Duration::from_secs(2);
const HOLDS: usize = 32;

/// One coordination request, still arriving.
struct Arriving {
    stream: UnixStream,
    data: Vec<u8>,
    since: Instant,
}

/// One coordination request for a worker.
struct Request {
    stream: UnixStream,
    data: String,
    peer: Option<(Process, i64)>,
    /// Only chooses the refusal. What the request means is the worker's to say.
    operation: String,
    /// The worker has said the rest: what it marks once this request's outcome
    /// may be unknown, and the message whose reservation it may hold. Both are
    /// empty for most requests.
    taken: bool,
    mark: String,
    message: String,
}

impl Request {
    fn new(stream: UnixStream, data: &[u8], peer: Option<(Process, i64)>) -> Request {
        let value: Value = serde_json::from_slice(data).unwrap_or(Value::Null);
        Request {
            stream,
            data: String::from_utf8_lossy(data).into_owned(),
            peer,
            operation: value["operation"].as_str().unwrap_or_default().to_string(),
            taken: false,
            mark: String::new(),
            message: String::new(),
        }
    }
}

/// What a readiness asker reads. A connection closed without either is the proof
/// that the registration is over.
const LEASE_READY: u8 = 1;
const LEASE_UNJUDGED: u8 = 2;

/// Somebody who is answered once a comparison that began after they asked says
/// that nothing changed.
enum Waiter {
    Lease(UnixStream),
    Direct(UnixStream, Vec<u8>, Option<(Process, i64)>, String),
}

pub struct Holder {
    start: Start,
    projmux: String,
    lease: UnixListener,
    coordination: UnixListener,
    image: OwnedFd,
    boot: String,

    arriving: Vec<Arriving>,
    /// The comparison under way, who waits for it, and who came after it began.
    comparing: Option<Exchange>,
    compared: Instant,
    waiting: Vec<Waiter>,
    next_waiting: Vec<Waiter>,

    worker: Option<Worker>,
    queue: VecDeque<Request>,
    inflight: HashMap<u64, Request>,
    next_id: u64,
    /// Host requests the worker waits for, by its own ids.
    relayed: Vec<(u64, Exchange)>,
    /// Reservations being ended for a worker that is gone. The next worker
    /// starts after them.
    undoing: Vec<Exchange>,
    worked: Instant,
    /// What each worker leaves to the next, unread here.
    state: String,
    unknown: Vec<String>,
    marks: Vec<String>,
    undo: HashMap<String, String>,

    /// A judgment is wanted, or under way. Lease askers are answered by one
    /// that was asked for after they came.
    judge: bool,
    judging: Option<Vec<UnixStream>>,
    lease_waiting: Vec<UnixStream>,
    /// Answered lease connections, oldest first.
    held: VecDeque<(UnixStream, Instant)>,
    judge_after: Instant,
    judge_again: Duration,
    over: Option<String>,
}

impl Holder {
    pub fn new(start: Start, projmux: &str, lease: UnixListener, coordination: UnixListener, image: OwnedFd) -> Holder {
        let now = Instant::now();
        Holder {
            start,
            projmux: projmux.to_string(),
            lease,
            coordination,
            image,
            boot: boot_id().unwrap_or_default(),
            arriving: Vec::new(),
            comparing: None,
            compared: now,
            waiting: Vec::new(),
            next_waiting: Vec::new(),
            worker: None,
            queue: VecDeque::new(),
            inflight: HashMap::new(),
            next_id: 0,
            relayed: Vec::new(),
            undoing: Vec::new(),
            worked: now,
            state: String::new(),
            unknown: Vec::new(),
            marks: Vec::new(),
            undo: HashMap::new(),
            judge: false,
            judging: None,
            lease_waiting: Vec::new(),
            held: VecDeque::new(),
            judge_after: now,
            judge_again: JUDGE_AGAIN,
            over: None,
        }
    }

    /// Serves until the registration is over. Then this process becomes projmux
    /// and this does not return, unless that fails.
    pub fn serve(mut self) {
        let _ = self.lease.set_nonblocking(true);
        let _ = self.coordination.set_nonblocking(true);
        while self.over.is_none() {
            self.wait();
            self.read_worker();
            self.read_relayed();
            self.undoing.retain_mut(|exchange| matches!(exchange.read(), Outcome::Waiting));
            // Before the connections, so that a comparison that has ended is
            // never taken for one that began after they came.
            self.read_comparison();
            self.accept();
            self.read_arriving();
            self.held.retain_mut(|(stream, since)| since.elapsed() < HOLD && still_open(stream));
            self.compare();
            self.run_worker();
        }
        self.finalize();
    }

    /// Sleeps until something can be read or written, or a time is up.
    fn wait(&self) {
        let mut fds: Vec<libc::pollfd> = Vec::new();
        let mut on = |fd: RawFd, events| fds.push(libc::pollfd { fd, events, revents: 0 });
        on(self.lease.as_raw_fd(), libc::POLLIN);
        on(self.coordination.as_raw_fd(), libc::POLLIN);
        self.arriving.iter().for_each(|arriving| on(arriving.stream.as_raw_fd(), libc::POLLIN));
        self.held.iter().for_each(|(stream, _)| on(stream.as_raw_fd(), libc::POLLIN));
        let exchanges = self.relayed.iter().map(|(_, exchange)| exchange);
        exchanges.chain(&self.undoing).chain(&self.comparing).for_each(|exchange| on(exchange.fd(), libc::POLLIN));
        if let Some(worker) = &self.worker {
            on(worker.output(), libc::POLLIN);
            if let Some(input) = worker.unsent_to() {
                on(input, libc::POLLOUT);
            }
        }
        // Every deadline is a whole number of ticks away at most, so a tick is
        // the longest sleep. Rounding up avoids a last one of no length.
        let mut left = TICK.saturating_sub(self.compared.elapsed());
        if self.comparing.is_some() {
            left = TICK;
        }
        if self.worker_rests() {
            left = left.min(LINGER.saturating_sub(self.worked.elapsed()));
        }
        // SAFETY: fds is a live array of that length.
        let ready = unsafe { libc::poll(fds.as_mut_ptr(), fds.len() as libc::nfds_t, left.as_millis() as i32 + 1) };
        // A connection that cannot be accepted for want of a descriptor stays
        // readable, and would otherwise turn this into a busy loop.
        if ready > 0 && self.starved(&fds[..2]) {
            std::thread::sleep(TICK);
        }
    }

    fn starved(&self, listeners: &[libc::pollfd]) -> bool {
        listeners.iter().any(|listener| listener.revents != 0) && {
            // SAFETY: a duplicate that is closed again at once.
            unsafe {
                let probe = libc::fcntl(self.image.as_raw_fd(), libc::F_DUPFD_CLOEXEC, 0);
                probe < 0 || libc::close(probe) != 0
            }
        }
    }

    fn accept(&mut self) {
        while let Ok((stream, _)) = self.lease.accept() {
            if stream.set_nonblocking(true).is_ok() {
                self.next_waiting.push(Waiter::Lease(stream));
            }
        }
        while let Ok((stream, _)) = self.coordination.accept() {
            if stream.set_nonblocking(true).is_ok() {
                self.arriving.push(Arriving { stream, data: Vec::new(), since: Instant::now() });
            }
        }
    }

    fn read_arriving(&mut self) {
        for mut arriving in std::mem::take(&mut self.arriving) {
            match read_to_end(&mut arriving.stream, &mut arriving.data) {
                Progress::Waiting if arriving.since.elapsed() < DEADLINE => self.arriving.push(arriving),
                Progress::Ended => self.requested(arriving),
                // projmux writes no such request: it is whole and bounded.
                Progress::Waiting | Progress::Failed => {}
            }
        }
    }

    fn requested(&mut self, Arriving { stream, data, .. }: Arriving) {
        let asker = peer(&self.boot, &stream);
        let parent = asker.as_ref().filter(|(asker, _)| asker.owner == own_uid()).map(|(_, parent)| *parent);
        match parent.and_then(|parent| self.start.direct(&data, parent)).map(str::to_string) {
            Some(answer) => self.next_waiting.push(Waiter::Direct(stream, data, asker, answer)),
            None => self.queue.push_back(Request::new(stream, &data, asker)),
        }
    }

    /// Begins a comparison when one is due and none is under way.
    fn compare(&mut self) {
        if self.comparing.is_some() || (self.next_waiting.is_empty() && self.compared.elapsed() < TICK) {
            return;
        }
        self.compared = Instant::now();
        self.waiting = std::mem::take(&mut self.next_waiting);
        let start = &self.start;
        let unchanged = start.sockets.iter().all(|socket| socket.unchanged())
            && process(&self.boot, start.provider.pid).is_some_and(|(now, _)| now == start.provider);
        if unchanged {
            let host = &start.host;
            self.comparing = Exchange::begin(&self.boot, &host.socket, &host.process, host.lookup.as_bytes());
        }
        if self.comparing.is_none() {
            self.compared_as(false);
        }
    }

    fn read_comparison(&mut self) {
        let same = match self.comparing.as_mut().map(Exchange::read) {
            None | Some(Outcome::Waiting) => return,
            Some(Outcome::Answered(answer)) => answer == self.start.host.answer.as_bytes(),
            Some(Outcome::Unanswered | Outcome::Failed) => false,
        };
        self.comparing = None;
        self.compared_as(same);
    }

    fn compared_as(&mut self, same: bool) {
        for waiter in std::mem::take(&mut self.waiting) {
            match waiter {
                Waiter::Lease(stream) if same => self.answer_lease(stream, LEASE_READY),
                Waiter::Lease(stream) => self.lease_waiting.push(stream),
                Waiter::Direct(stream, _, _, known) if same => answer(stream, known.as_bytes()),
                Waiter::Direct(stream, data, asker, _) => self.queue.push_back(Request::new(stream, &data, asker)),
            }
        }
        if same {
            self.judge_again = JUDGE_AGAIN;
            self.judge_after = Instant::now();
        } else if !self.lease_waiting.is_empty() || Instant::now() >= self.judge_after {
            self.judge = true;
        }
    }

    fn worker_rests(&self) -> bool {
        self.worker.as_ref().is_some_and(Worker::takes_requests) && self.inflight.is_empty() && self.judging.is_none()
    }

    /// Starts, feeds, and ends the worker.
    fn run_worker(&mut self) {
        let wanted = !self.queue.is_empty() || (self.judge && self.judging.is_none());
        if wanted && self.worker.is_none() && self.undoing.is_empty() {
            self.worker = Worker::start(&self.projmux, &self.image);
            match self.worker.as_mut() {
                Some(worker) => worker.send(
                    &json!({"t": "init", "data": self.start.handoff, "state": self.state, "unknown": self.unknown}),
                ),
                None => self.nothing_started(),
            }
        }
        let rests = self.worker_rests();
        let Some(worker) = self.worker.as_mut() else { return };
        worker.flush();
        worker.end_if_late();
        if !worker.takes_requests() {
            return;
        }
        if !wanted {
            if rests && self.worked.elapsed() >= LINGER {
                worker.retire();
            }
            return;
        }
        self.worked = Instant::now();
        for request in std::mem::take(&mut self.queue) {
            self.next_id += 1;
            let mut frame = json!({"t": "req", "id": self.next_id, "data": request.data});
            if let Some((asker, parent)) = &request.peer {
                frame["peer"] = asker.to_json();
                frame["parent"] = json!(parent);
            }
            worker.send(&frame);
            self.inflight.insert(self.next_id, request);
        }
        if self.judge && self.judging.is_none() {
            worker.send(&json!({"t": "judge"}));
            self.judge = false;
            self.judging = Some(std::mem::take(&mut self.lease_waiting));
        }
    }

    fn read_worker(&mut self) {
        let Some(worker) = self.worker.as_mut() else { return };
        let (frames, ended) = worker.read();
        for frame in frames {
            self.framed(&frame);
        }
        if ended {
            self.worker_ended();
        }
    }

    fn framed(&mut self, frame: &Value) {
        let text = |key: &str| frame[key].as_str().unwrap_or_default().to_string();
        let id = frame["id"].as_u64().unwrap_or_default();
        match frame["t"].as_str().unwrap_or_default() {
            "ready" => {
                if let Some(worker) = self.worker.as_mut() {
                    worker.ready = true;
                }
                self.worked = Instant::now();
            }
            "took" => {
                if let Some(request) = self.inflight.get_mut(&id) {
                    (request.taken, request.mark, request.message) = (true, text("data"), text("ref"));
                }
            }
            "mark" => self.marks.push(text("data")),
            "undo" => drop(self.undo.insert(text("ref"), text("undo"))),
            "host" => {
                if text("undo").is_empty() {
                    self.undo.remove(&text("ref"));
                } else {
                    self.undo.insert(text("ref"), text("undo"));
                }
                match self.ask_host(&text("data")) {
                    Some(exchange) => self.relayed.push((id, exchange)),
                    None => self.host_answered(id, Outcome::Failed),
                }
            }
            "resp" => {
                self.worked = Instant::now();
                self.state = text("state");
                // The state now holds what the init said.
                self.unknown.clear();
                if let Some(request) = self.inflight.remove(&id) {
                    // Another request may still be under the same mark.
                    if self.inflight.values().all(|other| other.mark != request.mark) {
                        self.marks.retain(|mark| *mark != request.mark);
                        self.undo.remove(&request.message);
                    }
                    if !text("data").is_empty() {
                        answer(request.stream, text("data").as_bytes());
                    }
                }
            }
            "verdict" => self.judged(&text("verdict"), text("evidence")),
            _ => {}
        }
    }

    fn judged(&mut self, verdict: &str, evidence: String) {
        self.worked = Instant::now();
        let askers = self.judging.take().unwrap_or_default();
        match verdict {
            "ended" => self.over = Some(evidence),
            "current" => askers.into_iter().for_each(|stream| self.answer_lease(stream, LEASE_READY)),
            _ => askers.into_iter().for_each(|stream| self.answer_lease(stream, LEASE_UNJUDGED)),
        }
        self.judge_later();
        self.judge = !self.lease_waiting.is_empty();
    }

    /// At the limit the oldest goes first: the newest asker is the one still to
    /// look.
    fn answer_lease(&mut self, mut stream: UnixStream, byte: u8) {
        if stream.write_all(&[byte]).is_ok() {
            if self.held.len() >= HOLDS {
                self.held.pop_front();
            }
            self.held.push_back((stream, Instant::now()));
        }
    }

    fn judge_later(&mut self) {
        self.judge_after = Instant::now() + self.judge_again;
        self.judge_again = (self.judge_again * 2).min(JUDGE_AGAIN_MAX);
    }

    fn ask_host(&self, request: &str) -> Option<Exchange> {
        let host = &self.start.host;
        Exchange::begin(&self.boot, &host.socket, &host.process, request.as_bytes())
    }

    fn read_relayed(&mut self) {
        for (id, mut exchange) in std::mem::take(&mut self.relayed) {
            match exchange.read() {
                Outcome::Waiting => self.relayed.push((id, exchange)),
                outcome => self.host_answered(id, outcome),
            }
        }
    }

    fn host_answered(&mut self, id: u64, outcome: Outcome) {
        let Some(worker) = self.worker.as_mut() else { return };
        worker.send(&match outcome {
            Outcome::Answered(data) => json!({"t": "host", "id": id, "data": String::from_utf8_lossy(&data)}),
            Outcome::Unanswered => json!({"t": "host", "id": id, "err": "unanswered"}),
            Outcome::Waiting | Outcome::Failed => json!({"t": "host", "id": id, "err": "failed"}),
        });
    }

    /// Settles what a worker held when it ended, by what it had said.
    fn worker_ended(&mut self) {
        let Some(worker) = self.worker.take() else { return };
        let started = worker.ready || worker.is_retired();
        worker.end();
        self.relayed.clear();
        for (_, request) in std::mem::take(&mut self.inflight) {
            // Marked is perhaps written, and one the worker had not taken may be
            // the same message. The caller hears nothing, which it records as
            // unknown.
            let unknown = if request.taken { self.marks.contains(&request.mark) } else { !self.marks.is_empty() };
            if !unknown {
                self.refuse(request);
            }
        }
        // No later worker tries these again.
        for mark in std::mem::take(&mut self.marks) {
            if !self.unknown.contains(&mark) {
                self.unknown.push(mark);
            }
        }
        for (_, undo) in std::mem::take(&mut self.undo) {
            self.undoing.extend(self.ask_host(&undo));
        }
        if let Some(askers) = self.judging.take() {
            askers.into_iter().for_each(|stream| self.answer_lease(stream, LEASE_UNJUDGED));
            self.judge_later();
        }
        if !started {
            self.nothing_started();
        }
    }

    /// No worker came up: whoever waits hears so, instead of another try.
    fn nothing_started(&mut self) {
        for request in std::mem::take(&mut self.queue) {
            self.refuse(request);
        }
        self.judge = false;
        for stream in std::mem::take(&mut self.lease_waiting) {
            self.answer_lease(stream, LEASE_UNJUDGED);
        }
        self.judge_later();
    }

    fn refuse(&self, request: Request) {
        answer(request.stream, self.start.refusal(&request.operation).as_bytes());
    }

    /// Becomes projmux, which clears the registration from this very pid. If it
    /// cannot, the owner's own cleanup finds the helper gone.
    fn finalize(mut self) {
        if let Some(worker) = self.worker.take() {
            worker.end();
        }
        let end = json!({"handoff": self.start.handoff, "evidence": self.over.unwrap_or_default()}).to_string();
        let Ok((input, mut output)) = pipe() else { return };
        // SAFETY: this program's own pipe. It takes the whole message at once,
        // as the start message fitted one too, or this fails.
        unsafe { libc::fcntl(output.as_raw_fd(), libc::F_SETFL, libc::O_NONBLOCK) };
        if output.write_all(end.as_bytes()).is_err() {
            return;
        }
        drop(output);
        let _ = projmux(&self.projmux, &self.image, "claude-endpoint-finalize").stdin(input).exec();
    }
}

/// An asker sends nothing: anything to read is its close.
fn still_open(stream: &mut UnixStream) -> bool {
    matches!(stream.read(&mut [0]), Err(error) if matches!(error.kind(), ErrorKind::WouldBlock | ErrorKind::Interrupted))
}

/// One small write into an empty buffer. An asker that is gone hears nothing.
fn answer(mut stream: UnixStream, data: &[u8]) {
    let _ = stream.write_all(data);
}
