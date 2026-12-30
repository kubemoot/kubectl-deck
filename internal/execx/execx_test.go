package execx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"testing"
	"time"
)

const helperEnv = "DECK_EXECX_HELPER"

// TestMain lets the test binary act as the program under test: with helperEnv set it prints its
// arguments as JSON, or sleeps, and exits.
func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "args":
		_ = json.NewEncoder(os.Stdout).Encode(os.Args[1:])
		os.Exit(0)
	case "fail":
		_, _ = os.Stderr.WriteString("secret-from-stderr")
		os.Exit(3)
	case "stdin":
		var b [64]byte
		n, _ := os.Stdin.Read(b[:])
		_, _ = os.Stdout.Write(b[:n])
		os.Exit(0)
	case "killed":
		if self, err := os.FindProcess(os.Getpid()); err == nil {
			_ = self.Kill()
		}
		time.Sleep(time.Hour)
	case "ready", "deaf":
		takeSignals(os.Getenv(helperEnv))
	case "hang":
		time.Sleep(time.Hour)
	}
	os.Exit(m.Run())
}

func helper(t *testing.T, mode string, args ...string) []string {
	t.Helper()
	t.Setenv(helperEnv, mode)
	return append([]string{os.Args[0]}, args...)
}

func TestArgumentsStayWhole(t *testing.T) {
	cases := [][]string{
		{"; rm -rf /"},
		{"$(touch pwned)", "`id`", "a b", "*"},
		{"&& echo hi", "| cat", "> out"},
		{"'quoted'", `"double"`, "$HOME", "~"},
		{""},
	}
	for _, want := range cases {
		argv := helper(t, "args", want...)
		out, err := OS{}.Output(context.Background(), argv, "")
		if err != nil {
			t.Fatalf("%q: %v", want, err)
		}
		var got []string
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("decode %q: %v", out, err)
		}
		if strings.Join(got, "\x00") != strings.Join(want, "\x00") || len(got) != len(want) {
			t.Errorf("arguments changed: got %q want %q", got, want)
		}
	}
}

func TestNoShellMeansNoExpansionOrSideEffect(t *testing.T) {
	dir := t.TempDir()
	marker := dir + "/pwned"
	argv := helper(t, "args", "; touch "+marker, "$(touch "+marker+")")
	if _, err := (OS{}).Output(context.Background(), argv, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("an argument was run as a command")
	}
}

func TestEmptyArgumentArrayIsRefused(t *testing.T) {
	for _, argv := range [][]string{nil, {}, {""}} {
		if _, err := (OS{}).Output(context.Background(), argv, ""); err == nil {
			t.Errorf("%q: want an error", argv)
		}
	}
}

func TestMissingProgramNamesItWithoutPath(t *testing.T) {
	_, err := OS{}.Output(context.Background(), []string{"/nonexistent/dir/deck-no-such-program"}, "")
	if err == nil || strings.Contains(err.Error(), "/nonexistent") {
		t.Fatalf("want an error naming only the base name, got %v", err)
	}
}

func TestFailureCarriesNeitherOutputNorArguments(t *testing.T) {
	marker := "arg-marker-" + strings.Repeat("z", 6)
	argv := helper(t, "fail", "--value="+marker)
	_, err := OS{}.Output(context.Background(), argv, "")
	if err == nil {
		t.Fatal("want an error")
	}
	for _, leak := range []string{"secret-from-stderr", marker} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("error leaks %q: %v", leak, err)
		}
	}
	if !strings.Contains(err.Error(), "status 3") {
		t.Errorf("error should name the status: %v", err)
	}
}

func TestStdinReachesTheProgram(t *testing.T) {
	argv := helper(t, "stdin")
	out, err := OS{}.Output(context.Background(), argv, "fed-value")
	if err != nil || string(out) != "fed-value" {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestTimeoutIsASafetyNet(t *testing.T) {
	argv := helper(t, "hang")
	_, err := OS{Timeout: 200 * time.Millisecond}.Output(context.Background(), argv, "")
	if err == nil || !strings.Contains(err.Error(), "in time") {
		t.Fatalf("want a timeout error, got %v", err)
	}
}

func TestRunnerFuncAdapts(t *testing.T) {
	var r Runner = RunnerFunc(func(context.Context, []string, string) ([]byte, error) { return []byte("x"), nil })
	if out, _ := r.Output(context.Background(), []string{"a"}, ""); string(out) != "x" {
		t.Fatal("adapter did not call the function")
	}
}

func TestStartReturnsWithoutWaiting(t *testing.T) {
	argv := helper(t, "args", "x")
	if err := Start(context.Background(), argv); err != nil {
		t.Fatal(err)
	}
	if err := Start(context.Background(), nil); err == nil {
		t.Fatal("empty argv must fail")
	}
}

func TestForegroundUsesTheGivenStreams(t *testing.T) {
	argv := helper(t, "args", "one")
	var out strings.Builder
	if err := Foreground(context.Background(), argv, strings.NewReader(""), &out, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "one") {
		t.Fatalf("got %q", out.String())
	}
}

func TestRunDiscardsOutputAndWaits(t *testing.T) {
	argv := helper(t, "args", "x")
	if err := (OS{}).Run(context.Background(), argv, ""); err != nil {
		t.Fatal(err)
	}
	failing := helper(t, "fail")
	if err := (OS{}).Run(context.Background(), failing, ""); err == nil || strings.Contains(err.Error(), "secret-from-stderr") {
		t.Fatalf("got %v", err)
	}
	if err := (OS{}).Run(context.Background(), nil, ""); err == nil {
		t.Fatal("empty argv must fail")
	}
}

func TestRunnerFuncRunUsesTheFunction(t *testing.T) {
	var got []string
	r := RunnerFunc(func(_ context.Context, argv []string, _ string) ([]byte, error) { got = argv; return nil, nil })
	if err := r.Run(context.Background(), []string{"a", "b"}, ""); err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestStartDetachedStartsAndReleases(t *testing.T) {
	argv := helper(t, "stdin")
	if err := StartDetached(context.Background(), argv, "fed"); err != nil {
		t.Fatal(err)
	}
	if err := StartDetached(context.Background(), nil, ""); err == nil {
		t.Fatal("empty argv must fail")
	}
	if err := StartDetached(context.Background(), []string{"/nonexistent/deck-no-such"}, ""); err == nil {
		t.Fatal("a missing program must fail")
	}
}

func TestDescribeKeepsTheCauseWhenThereIsNothingToUnwrap(t *testing.T) {
	err := describe(context.Background(), "/usr/bin/tool", errors.New("permission denied"))
	if err == nil || !strings.Contains(err.Error(), "tool could not run: permission denied") || strings.Contains(err.Error(), "/usr/bin") {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(err.Error(), "permission denied") || strings.HasSuffix(err.Error(), "<nil>") {
		t.Fatalf("the cause must not be nil: %v", err)
	}
}

// takeSignals says it is ready and reads its input to the end. Deaf, it takes interrupts and goes on.
func takeSignals(mode string) {
	if mode == "deaf" {
		signal.Notify(make(chan os.Signal, 1), os.Interrupt)
	}
	_, _ = os.Stdout.WriteString("ready")
	_, _ = io.ReadAll(os.Stdin)
	os.Exit(0)
}
