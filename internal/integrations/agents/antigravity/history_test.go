package antigravity

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const historyFixture = `import json,sys,time
def emit(**a): print(json.dumps(dict(jsonrpc='2.0',**a)),flush=True)
def update(sid,text): emit(method='session/update',params=dict(sessionId=sid,update=dict(sessionUpdate='agent_message_chunk',content=dict(type='text',text=text))))
for line in sys.stdin:
 n=json.loads(line)
 if n['method']=='initialize': emit(id=n['id'],result=dict(protocolVersion=1,agentCapabilities=dict(loadSession=sys.argv[1]!='unsupported')));continue
 assert n['method']=='session/load' and n['params']['cwd']==sys.argv[2]
 sid=n['params']['sessionId']
 if sys.argv[1]=='missing': emit(id=n['id'],error=dict(code=-32002,message='private'));continue
 if sys.argv[1]=='hang': time.sleep(60)
 if sys.argv[1]=='exit': sys.exit(3)
 update('other','foreign')
 for i in range(3): update(sid,str(i)*(2<<20 if i==1 else 10))
 emit(id=n['id'],result={})
 update(sid,'late')
`

func TestReadHistoryKeepsTheNewestOfOneConversation(t *testing.T) {
	const id = "01234567-89ab-4def-8123-456789abcdef"
	dir := t.TempDir()
	script := filepath.Join(t.TempDir(), "agy.py")
	if err := os.WriteFile(script, []byte(historyFixture), 0600); err != nil {
		t.Fatal(err)
	}
	read := func(ctx context.Context, mode string, keep int) (History, error) {
		cmd := exec.Command("python3", script, mode, dir)
		cmd.Dir = dir
		return readHistory(ctx, cmd, id, keep)
	}
	all, err := read(t.Context(), "ok", historyBytes)
	if err != nil || len(all.Updates) != 3 || all.Omitted != 0 || !strings.Contains(string(all.Updates[0]), "0000000000") || !strings.Contains(string(all.Updates[2]), "2222222222") {
		t.Fatal(len(all.Updates), all.Omitted, err)
	}
	bounded, err := read(t.Context(), "ok", 1<<20)
	if err != nil || len(bounded.Updates) != 1 || bounded.Omitted != 2 || !strings.Contains(string(bounded.Updates[0]), "2222222222") {
		t.Fatal(len(bounded.Updates), bounded.Omitted, err)
	}
	for mode, want := range map[string]string{"unsupported": ErrLoadUnsupported.Error(), "missing": "-32002", "exit": "ended before"} {
		if got, err := read(t.Context(), mode, historyBytes); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "private") || got.Updates != nil {
			t.Errorf("%s: %+v %v", mode, got, err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := read(ctx, "hang", historyBytes); err != context.DeadlineExceeded || time.Since(started) > 5*time.Second {
		t.Fatal(err, time.Since(started))
	}
}
