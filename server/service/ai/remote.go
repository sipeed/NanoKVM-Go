package ai

import (
	"context"
	"fmt"
	"time"

	"NanoKVM-Server/service/hid"
)

type HIDWriter interface {
	WriteKeyboardReport([]byte) error
	PressKey(context.Context, []byte) error // sends nothing if the context has ended
	WriteRelativeMouseReport([]byte) error
	WriteAbsoluteMouseReport([]byte) error
}

type Remote struct {
	hid     HIDWriter
	hidMu   hid.TypingLock
	release func()
}

func NewRemote() *Remote {
	return &Remote{
		hid: &routedHIDWriter{session: hid.InternalInputSessionAI},
		release: func() {
			_ = hid.ReleaseInputSession(hid.InternalInputSessionAI, "AI action complete")
		},
	}
}

func newRemoteWithHID(writer HIDWriter) *Remote {
	return &Remote{hid: writer, release: func() {}}
}

type routedHIDWriter struct {
	session uint64
}

func (writer *routedHIDWriter) WriteKeyboardReport(report []byte) error {
	return hid.RouteKeyboardInput(writer.session, report)
}

func (writer *routedHIDWriter) PressKey(ctx context.Context, report []byte) error {
	return hid.RouteKeyPress(ctx, writer.session, report)
}

func (writer *routedHIDWriter) WriteRelativeMouseReport(report []byte) error {
	return hid.RoutePointerInput(writer.session, report)
}

func (writer *routedHIDWriter) WriteAbsoluteMouseReport(report []byte) error {
	return hid.RoutePointerInput(writer.session, report)
}

func (r *Remote) releaseInput() {
	if r.release != nil {
		r.release()
	}
}

func (r *Remote) TypeText(ctx context.Context, text string, delay time.Duration) ([]rune, error) {
	reports, skipped := buildTypeReports(text)
	ctx, done := hid.TypingContext(ctx, "")
	defer done()
	if !r.hidMu.LockContext(ctx) {
		return skipped, context.Cause(ctx)
	}
	defer r.hidMu.Unlock()
	defer r.releaseInput()

	// Reports come in pairs: key down, key up. Stop only between pairs, so that no
	// key stays down.
	for i := 0; i < len(reports); i += 2 {
		err := hid.OneKeyPress(ctx, func() error {
			if err := r.hid.PressKey(ctx, reports[i]); err != nil {
				return err
			}
			waitForDelay(ctx, delay)
			return r.hid.WriteKeyboardReport(reports[i+1])
		})
		if err != nil {
			return skipped, err
		}
		waitForDelay(ctx, delay)
	}
	return skipped, nil
}

func waitForDelay(ctx context.Context, delay time.Duration) {
	if delay <= 0 {
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(delay):
	}
}

func (r *Remote) PressKeys(keys []string, hold time.Duration) error {
	report, err := buildKeyComboReport(keys)
	if err != nil {
		return err
	}
	r.hidMu.Lock()
	defer r.hidMu.Unlock()
	defer r.releaseInput()

	return hid.OneKeyPress(context.Background(), func() error {
		if err := r.hid.WriteKeyboardReport(report); err != nil {
			return err
		}
		if hold > 0 {
			time.Sleep(hold)
		}
		return r.hid.WriteKeyboardReport(keyUpReport)
	})
}

func (r *Remote) MoveAbsolute(x float64, y float64) error {
	report := buildAbsolutePointerReport(absoluteCoordinate(x), absoluteCoordinate(y), false, false)
	r.hidMu.Lock()
	defer r.hidMu.Unlock()
	defer r.releaseInput()

	return r.hid.WriteAbsoluteMouseReport(report)
}

func (r *Remote) TouchAbsolute(x float64, y float64, hold time.Duration) error {
	return r.TouchAbsoluteButton(x, y, "left", hold)
}

func (r *Remote) TouchAbsoluteButton(x float64, y float64, button string, hold time.Duration) error {
	hidX := absoluteCoordinate(x)
	hidY := absoluteCoordinate(y)
	secondary := button == "right"
	r.hidMu.Lock()
	defer r.hidMu.Unlock()
	defer r.releaseInput()

	if err := r.hid.WriteAbsoluteMouseReport(buildAbsolutePointerReport(hidX, hidY, true, secondary)); err != nil {
		return err
	}
	if hold > 0 {
		time.Sleep(hold)
	}
	return r.hid.WriteAbsoluteMouseReport(buildAbsolutePointerReport(hidX, hidY, false, false))
}

func (r *Remote) MoveRelative(deltaX int, deltaY int) error {
	reports, err := buildRelativeMoveReports(deltaX, deltaY)
	if err != nil {
		return err
	}
	r.hidMu.Lock()
	defer r.hidMu.Unlock()
	defer r.releaseInput()

	for _, report := range reports {
		if err := r.hid.WriteRelativeMouseReport(report); err != nil {
			return err
		}
	}
	return nil
}

func (r *Remote) Click(button string, clicks int, delay time.Duration) error {
	bit, err := mouseButtonBit(button)
	if err != nil {
		return err
	}
	clicks = clampInt(clicks, 1, 5)
	r.hidMu.Lock()
	defer r.hidMu.Unlock()
	defer r.releaseInput()

	for i := 0; i < clicks; i++ {
		if err := r.hid.WriteRelativeMouseReport(buildRelativeMouseReport(0, 0, bit, 0)); err != nil {
			return err
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		if err := r.hid.WriteRelativeMouseReport(buildRelativeMouseReport(0, 0, 0, 0)); err != nil {
			return err
		}
		if delay > 0 {
			time.Sleep(delay)
		}
	}
	return nil
}

func (r *Remote) Scroll(deltaY int) error {
	if reportsForDelta(deltaY) > maxRelativeMouseReports {
		return fmt.Errorf("scroll exceeds %d reports", maxRelativeMouseReports)
	}
	r.hidMu.Lock()
	defer r.hidMu.Unlock()
	defer r.releaseInput()

	for deltaY != 0 {
		wheel := clampInt(deltaY, -127, 127)
		if err := r.hid.WriteRelativeMouseReport(buildRelativeMouseReport(0, 0, 0, wheel)); err != nil {
			return err
		}
		deltaY -= wheel
	}
	return nil
}
