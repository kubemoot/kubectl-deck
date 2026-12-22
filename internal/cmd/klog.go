package cmd

import (
	"flag"
	"io"

	"k8s.io/klog/v2"
)

// silenceKlog stops client-go's logger from writing to the terminal. client-go reports some failures through klog (a
// forward whose local connection was reset, for one), in its own words and format, in the middle of deck's output. deck
// reports the same failures through the state of the forward, in its own words, so the logger writes nowhere: not to
// standard error, and not for an error either, which klog copies to standard error unless its threshold is raised.
func silenceKlog() {
	fs := flag.NewFlagSet("klog", flag.ContinueOnError)
	klog.InitFlags(fs)
	_ = fs.Set("logtostderr", "false")
	_ = fs.Set("alsologtostderr", "false")
	_ = fs.Set("stderrthreshold", "FATAL")
	klog.SetOutput(io.Discard)
}
