package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

// childEnv makes the test binary act as the command up runs: "report" prints its DECK_ variables and its input and exits
// with the status in DECK_CHILD_STATUS, "wait" says ready and waits for its input to end.
const (
	childEnv       = "DECK_CMD_CHILD"
	childStatusEnv = "DECK_CHILD_STATUS"
)

func runChild(mode string) {
	switch mode {
	case "report":
		var vars []string
		for _, v := range os.Environ() {
			if strings.HasPrefix(v, envPrefix+"GRAFANA") || strings.HasPrefix(v, envPrefix+"GIT") {
				vars = append(vars, v)
			}
		}
		slices.Sort(vars)
		in, _ := io.ReadAll(os.Stdin)
		fmt.Println(strings.Join(vars, "\n") + "\ninput=" + string(in))
		fmt.Fprintln(os.Stderr, "child-stderr")
	case "wait":
		fmt.Println("child-ready")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	case "signal", "stubborn":
		reportSignals(mode == "stubborn")
	case "bystander":
		_, _ = io.ReadAll(os.Stdin)
	}
	status, _ := strconv.Atoi(os.Getenv(childStatusEnv))
	os.Exit(status)
}

// reportSignals says ready, then names each signal it gets; it ends on the first one with status 7, or, stubborn, when
// its input ends.
func reportSignals(stubborn bool) {
	got := make(chan os.Signal, 4)
	signal.Notify(got, os.Interrupt, syscall.SIGTERM)
	ended := make(chan struct{})
	if stubborn {
		go func() {
			_, _ = io.ReadAll(os.Stdin)
			close(ended)
		}()
	}
	fmt.Println("child-ready")
	for {
		select {
		case sig := <-got:
			fmt.Println("got " + sig.String())
			if !stubborn {
				os.Exit(7)
			}
		case <-ended:
			return
		}
	}
}

func TestAnEntryNameBecomesAVariableName(t *testing.T) {
	for name, want := range map[string]string{
		"Grafana": "GRAFANA", "argo-cd": "ARGO_CD", "a.b c/d": "A_B_C_D", "x9": "X9", "café": "CAF_", "": "", "__": "__",
	} {
		if got := envName(name); got != want {
			t.Errorf("%q gives %q, want %q", name, got, want)
		}
	}
}

func TestTwoNamesThatGiveTheSameVariablesAreRefused(t *testing.T) {
	forwards := func(names ...string) (out []entry.Entry) {
		for _, n := range names {
			out = append(out, entry.Entry{Name: n, Kind: entry.KindForward})
		}
		return out
	}
	err := checkEnvNames(forwards("argo-cd", "Argo CD"))
	var usage usageError
	if !errors.As(err, &usage) || !strings.Contains(err.Error(), "DECK_ARGO_CD_URL") {
		t.Fatalf("%v", err)
	}
	if err := checkEnvNames(forwards("argo", "grafana")); err != nil {
		t.Fatal(err)
	}
	links := []entry.Entry{{Name: "a-b", Kind: entry.KindURL}, {Name: "a b", Kind: entry.KindForward}}
	if err := checkEnvNames(links); err != nil {
		t.Errorf("a link has no variables: %v", err)
	}
}

func TestTheURLVariableDropsOnlyABareSlash(t *testing.T) {
	const bare = "http://grafana.localhost:3000"
	for path, want := range map[string]string{"": bare, "/": bare, "/ui/": bare + "/ui/"} {
		env := commandEnv([]entry.Entry{{Name: "grafana", Kind: entry.KindForward}}, []upLine{{Address: bare + path}})
		if len(env) != 2 || env[0] != "DECK_GRAFANA_URL="+want || env[1] != "DECK_GRAFANA_PORT=3000" {
			t.Errorf("path %q: %v", path, env)
		}
	}
}

func TestSplitAtDash(t *testing.T) {
	for _, c := range []struct {
		args           []string
		dash           int
		names, command string
		bad            bool
	}{
		{[]string{"a", "b"}, -1, "a b", "", false},
		{[]string{"a", "ls", "-l"}, 1, "a", "ls -l", false},
		{[]string{"a"}, 1, "", "", true},
		{[]string{"ls"}, 0, "", "ls", false},
	} {
		names, command, err := splitAtDash(c.args, c.dash)
		if (err != nil) != c.bad || strings.Join(names, " ") != c.names || strings.Join(command, " ") != c.command {
			t.Errorf("%v %d: %v %v %v", c.args, c.dash, names, command, err)
		}
	}
}

func upWith(t *testing.T, h *harness, args ...string) error {
	t.Helper()
	return h.run(t, append([]string{"up", "--context", "c"}, args...)...)
}

func TestUpRunsTheCommandWithEachForwardsAddressAndExitsWithItsStatus(t *testing.T) {
	for _, status := range []int{0, 3} {
		h := upHarness(t)
		t.Setenv(childEnv, "report")
		t.Setenv(childStatusEnv, strconv.Itoa(status))
		err := upWith(t, h, "Grafana", "--", os.Args[0])
		if status == 0 && err != nil || status != 0 && (err == nil || exitStatus(err) != status) {
			t.Fatalf("status %d: %v", status, err)
		}
		checkChildRan(t, h)
	}
}

// checkChildRan says the command saw its variables, kept standard output to itself and left no forward running.
func checkChildRan(t *testing.T, h *harness) {
	t.Helper()
	out, errOut := h.out.String(), h.errOut.String()
	for _, want := range []string{"DECK_GRAFANA_PORT=3000\n", "DECK_GRAFANA_URL=http://grafana.localhost:3000", "input="} {
		if !strings.Contains(out, want) {
			t.Errorf("%q lacks %q", out, want)
		}
	}
	if strings.Contains(out, "ready\n") || !strings.Contains(errOut, "child-stderr") || !strings.Contains(errOut, "Grafana\t") {
		t.Errorf("out %q err %q", out, errOut)
	}
	if !h.handle.isStopped() {
		t.Error("the forward deck started is stopped when the command ends")
	}
}

func TestUpDoesNotRunTheCommandWhenAForwardCannotComeUp(t *testing.T) {
	h := upHarness(t)
	h.failTarget("svc/grafana")
	t.Setenv(childEnv, "report")
	err := upWith(t, h, "Grafana", "--", os.Args[0])
	if !errors.Is(err, errUpFailed) || exitStatus(err) != 1 || h.out.String() != "" {
		t.Fatalf("%v: %q", err, h.out.String())
	}
}

func TestUpRefusesACommandItCannotRunBeforeStartingAnything(t *testing.T) {
	for _, c := range []struct {
		args []string
		exit int
		says string
	}{
		{[]string{"Grafana", "--"}, exitUsage, "needs a command"},
		{[]string{"Grafana", "--", "no-such-program-for-deck"}, 1, "not found"},
		{[]string{"--", "true"}, exitUsage, "at least one entry"},
	} {
		h := upHarness(t)
		err := upWith(t, h, c.args...)
		if err == nil || exitStatus(err) != c.exit || !strings.Contains(err.Error(), c.says) || h.out.String() != "" {
			t.Errorf("%v: %v", c.args, err)
		}
	}
}

func TestUpSaysAForwardIsLostAndTheCommandKeepsRunning(t *testing.T) {
	h := upHarness(t)
	t.Setenv(childEnv, "wait")
	in, feed := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- h.runIn(t, in, "up", "Grafana", "--context", "c", "--", os.Args[0])
	}()
	h.out.waitFor("child-ready")
	h.handle.set(forward.Status{State: forward.Lost, Reason: "the service is gone", LocalPort: 3000})
	h.errOut.waitFor("the service is gone")
	_, _ = feed.Write([]byte("end\n"))
	_ = feed.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestACommandsExitSaysNothingMore(t *testing.T) {
	var out strings.Builder
	sayFailure(&out, commandExit{4})
	if out.String() != "" || exitStatus(commandExit{4}) != 4 {
		t.Fatalf("%q", out.String())
	}
	sayFailure(&out, errUpFailed)
	if !strings.HasPrefix(out.String(), "kubectl-deck: ") {
		t.Fatalf("%q", out.String())
	}
}
