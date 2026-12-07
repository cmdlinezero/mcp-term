package internal

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestFenceDeadlineAttributes(t *testing.T) {
	for _, tc := range []struct {
		attrs string
		want  time.Duration
		bad   bool
	}{
		{`timeout="10m"`, 10 * time.Minute, false}, {`timeout=24h`, 24 * time.Hour, false},
		{``, 0, false}, {`timeout=0s`, 0, true}, {`timeout=-1s`, 0, true}, {`timeout=25h`, 0, true}, {`timeout=oops`, 0, true}, {`interrupt=ctrl-c`, 0, true}, {`file="x.sh" timeout=1s`, 0, true},
	} {
		cs, err := ParseLab([]byte("```bash {terminal=true " + tc.attrs + "}\necho ok\n```\n"))
		if (err != nil) != tc.bad {
			t.Fatalf("%s: %v", tc.attrs, err)
		}
		if !tc.bad && (len(cs) != 1 || cs[0].Timeout != tc.want) {
			t.Fatalf("%s: %+v", tc.attrs, cs)
		}
	}
}
func TestFenceDeadlineExecution(t *testing.T) {
	cwd := t.TempDir()
	e := executeLabShell(context.Background(), "echo ok", cwd, time.Second)
	if e.ExitCode != 0 || !strings.Contains(e.Stdout, "ok") {
		t.Fatal(e)
	}
	start := time.Now()
	e = executeLabShell(context.Background(), "sleep 10 & wait", cwd, 100*time.Millisecond)
	if e.ExitCode != -1 || !strings.Contains(e.Stderr, "context deadline exceeded") || time.Since(start) > 3*time.Second {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	e = executeLabShell(ctx, "sleep 10", cwd, time.Minute)
	if e.ExitCode != -1 || !strings.Contains(e.Stderr, "context deadline exceeded") {
		t.Fatal(e)
	}
}
