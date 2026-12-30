package forward

import (
	"errors"
	"testing"
	"time"
)

// fakeMachine drives a Sensor: its ticks, clocks and addresses are what the test says.
type fakeMachine struct {
	ticks     chan time.Time
	stopped   chan struct{}
	wall      time.Time
	mono      time.Duration
	addresses string
	failing   bool
}

func (m *fakeMachine) sensor() *Sensor {
	return &Sensor{
		Ticks: func() (<-chan time.Time, func()) { return m.ticks, func() { close(m.stopped) } },
		Clock: func() (time.Time, time.Duration) { return m.wall, m.mono },
		Addresses: func() (string, error) {
			if m.failing {
				return "", errors.New("no interfaces")
			}
			return m.addresses, nil
		},
	}
}

// tick runs one look and returns when it is done: the second send is taken only after the first look ended. The test
// changes the machine only between calls, while the sensor waits.
func (m *fakeMachine) tick() {
	m.ticks <- m.wall
	m.ticks <- m.wall
}

func (m *fakeMachine) pass(wall, mono time.Duration) {
	m.wall = m.wall.Add(wall)
	m.mono += mono
}

func TestTheSensorSignalsAWakeAndAChangeOfAddresses(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(m *fakeMachine)
		want   bool
	}{
		"nothing happened":       {func(m *fakeMachine) { m.pass(sensorPeriod, sensorPeriod) }, false},
		"a slow tick":            {func(m *fakeMachine) { m.pass(time.Minute, time.Minute) }, false},
		"a small clock step":     {func(m *fakeMachine) { m.pass(sensorPeriod+sleepLeapOver, sensorPeriod) }, false},
		"a sleep":                {func(m *fakeMachine) { m.pass(time.Hour, sensorPeriod) }, true},
		"the clock set back":     {func(m *fakeMachine) { m.pass(-time.Hour, sensorPeriod) }, false},
		"a new address":          {func(m *fakeMachine) { m.addresses = "en0 10.0.0.9/24" }, true},
		"addresses not readable": {func(m *fakeMachine) { m.failing, m.addresses = true, "other" }, false},
	} {
		m := &fakeMachine{ticks: make(chan time.Time), stopped: make(chan struct{}), wall: time.Unix(1000, 0), addresses: "en0 10.0.0.2/24"}
		events, stop := m.sensor().Subscribe()
		tc.change(m)
		m.tick()
		select {
		case <-events:
			if !tc.want {
				t.Errorf("%s: signalled", name)
			}
		default:
			if tc.want {
				t.Errorf("%s: no signal", name)
			}
		}
		stop()
		<-m.stopped
	}
}

func TestTheSensorRunsOnlyWhileSomebodyListens(_ *testing.T) {
	m := &fakeMachine{ticks: make(chan time.Time), stopped: make(chan struct{})}
	s := m.sensor()
	first, stopFirst := s.Subscribe()
	second, stopSecond := s.Subscribe()
	m.addresses = "new"
	m.tick()
	<-first
	<-second
	stopFirst()
	m.tick() // still running for the second
	stopSecond()
	<-m.stopped
}

func TestTheRealMachineCanBeLookedAt(t *testing.T) {
	wall, mono := realClock()
	if wall.IsZero() || mono < 0 {
		t.Fatalf("clock = %v %v", wall, mono)
	}
	if _, err := interfaceAddresses(); err != nil {
		t.Fatal(err)
	}
	var s Sensor
	_, stop := s.Subscribe()
	stop()
}
