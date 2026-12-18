package treadmill

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"tinygo.org/x/bluetooth"
)

const (
	// namePrefix skips "PitPat-World", a Bluetooth audio device with the same brand prefix and no treadmill service.
	namePrefix  = "PitPat-T"
	serviceUUID = "0000fba0-0000-1000-8000-00805f9b34fb"
	notifyUUID  = "0000fba2-0000-1000-8000-00805f9b34fb"
)

// errNotFound is a scan that ended on its own without a treadmill; callers only see it wrapped.
var errNotFound = errors.New("no PitPat treadmill found")

// BLE is the Radio backed by the system Bluetooth adapter.
type BLE struct {
	adapter *bluetooth.Adapter
	current atomic.Pointer[bleSession]
}

// NewBLE returns a Radio on the default Bluetooth adapter.
func NewBLE() *BLE {
	b := &BLE{adapter: bluetooth.DefaultAdapter}
	b.adapter.SetConnectionStateHandler(func(d bluetooth.Device, st bluetooth.ConnectionState) {
		if s := b.current.Load(); s != nil && !st.Connected && s.addr == d.Address {
			s.finish()
		}
	})

	return b
}

// Connect scans for a PitPat treadmill, connects and subscribes. It never writes to the treadmill.
func (b *BLE) Connect(ctx context.Context, notify func([]byte)) (Session, error) {
	if err := b.adapter.Enable(); err != nil {
		return nil, fmt.Errorf("enable bluetooth: %w", err)
	}

	addr, err := b.find(ctx)
	if err != nil {
		return nil, err
	}

	dev, err := untilDone(ctx,
		func() (bluetooth.Device, error) {
			d, err := b.adapter.Connect(addr, bluetooth.ConnectionParams{})
			if err != nil {
				return d, fmt.Errorf("connect: %w", err)
			}

			return d, nil
		},
		func(d bluetooth.Device) { b.discard(addr, d.Disconnect) })
	if err != nil {
		return nil, err
	}

	sess := &bleSession{dev: dev, addr: addr, done: make(chan struct{})}
	b.current.Store(sess)

	if err := subscribe(dev, notify); err != nil {
		_ = sess.Close()

		return nil, err
	}

	return sess, nil
}

// discard drops a connection nobody is waiting for any more, unless a live session already holds that
// address: BlueZ has one device object per address, so disconnecting would end the live session too.
func (b *BLE) discard(addr bluetooth.Address, disconnect func() error) {
	if s := b.current.Load(); s != nil && s.addr == addr {
		select {
		case <-s.done:
		default:
			return
		}
	}

	_ = disconnect()
}

// untilDone runs call, which takes no context, and returns early with ctx's error if ctx ends first.
// A cancelled call gets the "connect:" prefix here, because the caller won't add it a second time.
// A call that succeeds after that is undone with discard, so no connection outlives the caller.
func untilDone[T any](ctx context.Context, call func() (T, error), discard func(T)) (T, error) {
	type result struct {
		v   T
		err error
	}

	done := make(chan result, 1)

	go func() {
		v, err := call()
		done <- result{v, err}
	}()

	select {
	case r := <-done:
		return r.v, r.err
	case <-ctx.Done():
		go func() {
			if r := <-done; r.err == nil { // a failed call has no connection, and r.v is the zero value
				discard(r.v)
			}
		}()

		var zero T

		return zero, fmt.Errorf("connect: %w", ctx.Err())
	}
}

func (b *BLE) find(ctx context.Context) (bluetooth.Address, error) {
	found := make(chan bluetooth.Address, 1)
	scanned := make(chan error, 1)

	go func() {
		scanned <- b.adapter.Scan(func(a *bluetooth.Adapter, r bluetooth.ScanResult) {
			if strings.HasPrefix(r.LocalName(), namePrefix) {
				select {
				case found <- r.Address:
				default:
				}

				_ = a.StopScan()
			}
		})
	}()

	select {
	case err := <-scanned:
		select {
		case addr := <-found:
			return addr, nil
		default:
		}

		if err == nil {
			err = errNotFound
		}

		return bluetooth.Address{}, fmt.Errorf("scan: %w", err)
	case <-ctx.Done():
		_ = b.adapter.StopScan()

		return bluetooth.Address{}, fmt.Errorf("scan: %w", ctx.Err())
	}
}

func subscribe(dev bluetooth.Device, notify func([]byte)) error {
	svcID, err := bluetooth.ParseUUID(serviceUUID)
	if err != nil {
		return fmt.Errorf("service uuid: %w", err)
	}

	chrID, err := bluetooth.ParseUUID(notifyUUID)
	if err != nil {
		return fmt.Errorf("characteristic uuid: %w", err)
	}

	svcs, err := dev.DiscoverServices([]bluetooth.UUID{svcID})
	if err != nil {
		return fmt.Errorf("discover services: %w", err)
	}

	chrs, err := svcs[0].DiscoverCharacteristics([]bluetooth.UUID{chrID})
	if err != nil {
		return fmt.Errorf("discover characteristics: %w", err)
	}

	if err := chrs[0].EnableNotifications(notify); err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}

	return nil
}

type bleSession struct {
	dev  bluetooth.Device
	addr bluetooth.Address
	done chan struct{}
	once sync.Once
}

func (s *bleSession) Done() <-chan struct{} { return s.done }

func (s *bleSession) Close() error {
	defer s.finish()

	if err := s.dev.Disconnect(); err != nil {
		return fmt.Errorf("disconnect: %w", err)
	}

	return nil
}

func (s *bleSession) finish() { s.once.Do(func() { close(s.done) }) }
