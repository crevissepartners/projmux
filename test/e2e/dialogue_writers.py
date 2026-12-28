"""Exact owned writer births: capture them before a teardown, then prove their exit."""
import os
import pathlib
import selectors
import time


class OwnedWriterBarrier:
    """Wait for exact captured Linux births; never signal a discovered process."""
    def __init__(self,root):
        if not hasattr(os,"pidfd_open"):
            raise RuntimeError("owned writer exit proof requires Linux pidfd")
        self.root=str(root); self.writers={}; self.excluded={os.getpid()}
        parent=os.getppid()
        while parent>1 and parent not in self.excluded:
            self.excluded.add(parent)
            item=self.observe(parent)
            if item is None: break
            parent=item[1]

    @staticmethod
    def observe(pid):
        try:
            path=pathlib.Path("/proc",str(pid)); info=path.stat()
            if info.st_uid!=os.getuid(): return None
            raw=(path/"stat").read_text(); end=raw.rfind(")"); fields=raw[end+1:].split()
            if end<0 or len(fields)<20 or fields[0] in ("Z","X"): return None
            boot=pathlib.Path("/proc/sys/kernel/random/boot_id").read_text().strip()
            return {"pid":pid,"ownerUID":info.st_uid,"start":"linux:"+boot+":"+fields[19]},int(fields[1])
        except (FileNotFoundError,ProcessLookupError,PermissionError):
            return None

    def track(self,identity):
        pid=identity["pid"]
        if pid<=1 or pid in self.excluded: return
        if pid in self.writers:
            if self.writers[pid][0]!=identity:
                raise RuntimeError("owned writer PID replaced; root retained")
            return
        current=self.observe(pid)
        if current is None or current[0]!=identity: return
        try: fd=os.pidfd_open(pid,0)
        except ProcessLookupError: return
        current=self.observe(pid)
        if current is None or current[0]!=identity:
            os.close(fd); return
        self.writers[pid]=(identity,fd)

    def capture(self,seeds=()):
        for identity in seeds: self.track(identity)
        snapshot={}
        for path in pathlib.Path("/proc").iterdir():
            if not path.name.isdigit(): continue
            pid=int(path.name)
            if pid in self.excluded: continue
            observed=self.observe(pid)
            if observed is None: continue
            snapshot[pid]=observed
            try:
                cwd=os.readlink(path/"cwd")
                if cwd==self.root or cwd.startswith(self.root+os.sep): self.track(observed[0])
            except (FileNotFoundError,ProcessLookupError,PermissionError): pass
            try: args=(path/"cmdline").read_bytes().split(b"\0")
            except (FileNotFoundError,ProcessLookupError,PermissionError): continue
            # Exact path arguments, including --registry=<path>, rather than
            # substring process names. Values are never retained or printed.
            for raw in args:
                value=os.fsdecode(raw)
                if "=" in value: value=value.split("=",1)[1]
                if value==self.root or value.startswith(self.root+os.sep):
                    self.track(observed[0]); break
        # Retain births even when a captured supervisor later reparents. Its
        # already-running descendants are part of the same owned teardown.
        changed=True
        while changed:
            changed=False
            for pid,(identity,parent) in snapshot.items():
                if pid not in self.writers and parent in self.writers:
                    self.track(identity); changed=pid in self.writers or changed

    def wait(self,timeout,on_wait=lambda:None):
        deadline=time.monotonic()+timeout
        self.capture()
        on_wait()
        exited=set()
        while True:
            pending=[fd for _,fd in self.writers.values() if fd not in exited]
            if not pending:
                before=len(self.writers); self.capture()
                if len(self.writers)==before: return
                continue
            remaining=deadline-time.monotonic()
            if remaining<=0: raise RuntimeError("owned writer exit deadline; root retained")
            with selectors.DefaultSelector() as poller:
                for fd in pending: poller.register(fd,selectors.EVENT_READ)
                ready=poller.select(remaining)
                if not ready: raise RuntimeError("owned writer exit deadline; root retained")
                exited.update(key.fd for key,_ in ready)
            self.capture()

    def close(self):
        for _,fd in self.writers.values(): os.close(fd)


def close_owned_writers(root,teardown,seeds=(),timeout=20,on_wait=lambda:None,proof_callback=lambda _:None):
    barrier=OwnedWriterBarrier(root)
    try:
        barrier.capture(seeds)  # Before delete intent or tmux teardown.
        teardown(barrier)
        barrier.wait(timeout,on_wait)
        proof={"version":1,"allCapturedWriterBirthsAbsent":True,
               "writers":[identity for identity,_ in barrier.writers.values()]}
        proof_callback(proof)
        return proof
    except Exception:
        proof_callback({"version":1,"allCapturedWriterBirthsAbsent":False,
                        "writers":[identity for identity,_ in barrier.writers.values()]})
        raise
    finally:
        barrier.close()
