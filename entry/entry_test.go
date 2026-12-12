package entry

import (
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWorkerArguments(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"worker", "digest"}, "worker queue:work --queue=digest --concurrency=2"},
		{[]string{"worker", "digest", "--concurrency=4", "--stop-when-empty"}, "worker queue:work --queue=digest --concurrency=4 --stop-when-empty"},
		{[]string{"worker", "agent", "--sleep=250ms"}, "worker agent:work --sleep=250ms"},
		{[]string{"worker", "--queue=enrich"}, "worker queue:work --queue=enrich"},
	} {
		if got := strings.Join(must(t, "worker", c.in), " "); got != c.want {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
	all := must(t, "worker", []string{"worker", "--stop-when-empty"})
	if all[1] != "queue:work" || !slices.ContainsFunc(all, func(a string) bool { return strings.HasPrefix(a, "--queue=mail,privacy,billing,digest,") }) {
		t.Errorf("%q", all)
	}
}

func TestTheProgramsName(t *testing.T) {
	for program, want := range map[string]string{
		"fetcher": "fetcher fetcher:run --once",
		"eval":    "eval eval:run --once",
		"web":     "web --once",
		"main":    "main --once",
		"web.exe": "web.exe --once",
	} {
		if got := strings.Join(must(t, program, []string{program, "--once"}), " "); got != want {
			t.Errorf("%s: %q, want %q", program, got, want)
		}
	}
}

func must(t *testing.T, program string, args []string) []string {
	t.Helper()
	out, err := Args(program, args)
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// A name that isn't one of the program's is refused, not run as web.
func TestAnUnknownNameIsRefused(t *testing.T) {
	for _, program := range []string{"wroker", "app", "web2", ""} {
		if out, err := Args(program, []string{program}); err == nil || !strings.Contains(err.Error(), "web, worker, fetcher or eval") {
			t.Errorf("%q: %q, %v", program, out, err)
		}
	}
}

// The program started under a wrong name says why and exits with 2.
func TestTheProgramExitsWith2UnderAnUnknownName(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the program")
	}
	dir := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(dir, "wroker"), "../cmd/web")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	out, err := exec.Command(filepath.Join(dir, "wroker"), "--help").CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(out), `"wroker" isn't one of this program's names`) {
		t.Errorf("exit %v: %s", err, out)
	}
}
