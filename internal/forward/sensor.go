package forward

import (
	"context"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// The low rate of the sensor, and how far wall-clock time has to run ahead of monotonic time between two looks to mean
// the machine slept: a monotonic clock does not count the time asleep.
const (
	sensorPeriod  = 5 * time.Second
	sleepLeapOver = 10 * time.Second
)

// Signals tells a forward that the machine changed in a way that may have brought the cluster back.
type Signals interface {
	// Subscribe delivers a signal for each change until stop is called.
	Subscribe() (events <-chan struct{}, stop func())
}

// Sensor detects a wake from sleep and a change of the machine's network addresses. It only detects: it retries nothing.
// The zero value looks at the real clock and the real interfaces, and it runs only while somebody is subscribed.
type Sensor struct {
	// Ticks, Clock and Addresses are replaced by tests: the looks, the wall-clock and monotonic time, and the addresses.
	Ticks     func() (ticks <-chan time.Time, stop func())
	Clock     func() (wall time.Time, mono time.Duration)
	Addresses func() (string, error)

	mu     sync.Mutex
	subs   map[chan struct{}]bool
	cancel context.CancelFunc
}

var _ Signals = (*Sensor)(nil)

// Subscribe starts the sensor with the first subscriber and ends it with the last.
func (s *Sensor) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.subs) == 0 {
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		s.subs = map[chan struct{}]bool{}
		// The first look is taken before Subscribe returns, so no change after it is missed.
		last := s.look(sample{})
		safego.Go(func() { s.run(ctx, last) })
	}
	s.subs[ch] = true
	return ch, func() { s.drop(ch) }
}

func (s *Sensor) drop(ch chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.subs, ch)
	if len(s.subs) == 0 && s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

// sample is one look of the sensor.
type sample struct {
	wall      time.Time
	mono      time.Duration
	addresses string
}

// look reads the clocks and the addresses; addresses that cannot be read are taken as unchanged.
func (s *Sensor) look(before sample) sample {
	clock, addresses := s.Clock, s.Addresses
	if clock == nil {
		clock = realClock
	}
	if addresses == nil {
		addresses = interfaceAddresses
	}
	now := sample{addresses: before.addresses}
	now.wall, now.mono = clock()
	if found, err := addresses(); err == nil {
		now.addresses = found
	}
	return now
}

// changed says the machine slept between the two looks, or its addresses differ.
func changed(before, now sample) bool {
	slept := now.wall.Sub(before.wall)-(now.mono-before.mono) > sleepLeapOver
	return slept || before.addresses != now.addresses
}

func (s *Sensor) run(ctx context.Context, last sample) {
	ticks := s.Ticks
	if ticks == nil {
		ticks = realTicks
	}
	c, stop := ticks()
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c:
		}
		now := s.look(last)
		if changed(last, now) {
			s.signal()
		}
		last = now
	}
}

func (s *Sensor) signal() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func realTicks() (<-chan time.Time, func()) {
	t := time.NewTicker(sensorPeriod)
	return t.C, t.Stop
}

// processStart anchors the monotonic reading of realClock.
var processStart = time.Now()

// realClock is the wall-clock time without its monotonic reading, and the monotonic time since the process started.
func realClock() (time.Time, time.Duration) {
	now := time.Now()
	return now.Round(0), now.Sub(processStart)
}

// interfaceAddresses is every address of the machine's interfaces that are up, in one sorted line.
func interfaceAddresses() (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	var out []string
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			return "", err
		}
		for _, a := range addrs {
			out = append(out, i.Name+" "+a.String())
		}
	}
	slices.Sort(out)
	return strings.Join(out, ","), nil
}
