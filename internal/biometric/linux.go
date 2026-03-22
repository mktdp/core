//go:build linux
// +build linux

package biometric

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/mktdp/core/internal/models"
)

const (
	fprintdService      = "net.reactivated.Fprint"
	fprintdManagerPath  = "/net/reactivated/Fprint/Manager"
	fprintdManagerIface = "net.reactivated.Fprint.Manager"
	fprintdDeviceIface  = "net.reactivated.Fprint.Device"
)

type linuxProvider struct {
	cfg        *Config
	conn       *dbus.Conn
	devicePath dbus.ObjectPath
	device     dbus.BusObject
	manager    dbus.BusObject

	mu          sync.RWMutex
	currentOp   *models.OperationStatus
	enrollChan  chan models.EnrollProgress
	verifyChan  chan models.VerifyProgress
	signalChan  chan *dbus.Signal
	cancelSigs  context.CancelFunc
	initialized bool
	enrollStage int
	enrollTotal int
}

func newLinuxProvider(cfg *Config) (BiometricProvider, error) {
	if cfg.MaxConcurrency == 0 {
		cfg.MaxConcurrency = 1
	}
	return &linuxProvider{
		cfg:       cfg,
		currentOp: &models.OperationStatus{},
	}, nil
}

func (p *linuxProvider) Initialize(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.initialized {
		return nil
	}

	var err error
	if p.cfg.DBusSessionAddress != "" {
		p.conn, err = dbus.Dial(p.cfg.DBusSessionAddress)
		if err != nil {
			return fmt.Errorf("failed to connect to DBus: %w", err)
		}
		if err = p.conn.Auth(nil); err != nil {
			p.conn.Close()
			return fmt.Errorf("DBus auth failed: %w", err)
		}
		if err = p.conn.Hello(); err != nil {
			p.conn.Close()
			return fmt.Errorf("DBus hello failed: %w", err)
		}
	} else {
		p.conn, err = dbus.ConnectSessionBus()
		if err != nil {
			return fmt.Errorf("failed to connect session bus: %w", err)
		}
	}

	p.manager = p.conn.Object(fprintdService, fprintdManagerPath)

	// Discover device
	if p.cfg.FprintDevicePath != "" {
		p.devicePath = dbus.ObjectPath(p.cfg.FprintDevicePath)
	} else {
		var devicePath dbus.ObjectPath
		err = p.manager.CallWithContext(ctx, fprintdManagerIface+".GetDefaultDevice", 0).Store(&devicePath)
		if err != nil {
			p.conn.Close()
			return fmt.Errorf("failed to get default device: %w", err)
		}
		p.devicePath = devicePath
	}

	p.device = p.conn.Object(fprintdService, p.devicePath)

	p.signalChan = make(chan *dbus.Signal, 10)
	p.conn.Signal(p.signalChan)
	// Ensure we receive only device signals
	matchRule := fmt.Sprintf("type='signal',interface='%s',path='%s'", fprintdDeviceIface, p.devicePath)
	_ = p.conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, matchRule).Err

	var sigCtx context.Context
	sigCtx, p.cancelSigs = context.WithCancel(context.Background())
	go p.listenSignals(sigCtx)

	// Claim/release is done per-operation

	p.initialized = true
	return nil
}

func (p *linuxProvider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.initialized {
		return nil
	}

	if p.cancelSigs != nil {
		p.cancelSigs()
	}

	if p.conn != nil {
		p.conn.Close()
	}

	p.initialized = false
	return nil
}

func (p *linuxProvider) GetStatus(ctx context.Context) (*models.StatusResponse, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if !p.initialized {
		return nil, errors.New("provider not initialized")
	}

	status := &models.StatusResponse{
		DeviceAvailable: true,
		DevicePath:      string(p.devicePath),
		InProgress:      p.currentOp.InProgress,
		CurrentOp:       p.currentOp.Type,
	}

	if scanType, err := p.device.GetProperty(fprintdDeviceIface + ".scan-type"); err == nil {
		status.ScanType = scanType.Value().(string)
	}
	if numStages, err := p.device.GetProperty(fprintdDeviceIface + ".num-enroll-stages"); err == nil {
		status.NumEnrollStages = int(numStages.Value().(int32))
	}
	return status, nil
}

func (p *linuxProvider) EnrollStart(ctx context.Context, username, finger string, progress chan<- models.EnrollProgress) error {
	p.mu.Lock()
	if p.currentOp.InProgress {
		p.mu.Unlock()
		return errors.New("operation already in progress")
	}
	p.currentOp = &models.OperationStatus{
		InProgress: true,
		Type:       "enroll",
		Username:   username,
		Finger:     finger,
		StartTime:  time.Now(),
	}
	p.enrollChan = make(chan models.EnrollProgress, 10)
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		p.currentOp.InProgress = false
		p.enrollChan = nil
		p.mu.Unlock()
		if p.device != nil {
			_ = p.device.Call(fprintdDeviceIface+".Release", 0)
		}
	}()

	// Number of stages
	numStages := 5
	if prop, err := p.device.GetProperty(fprintdDeviceIface + ".num-enroll-stages"); err == nil {
		numStages = int(prop.Value().(int32))
	}
	p.mu.Lock()
	p.enrollStage = 0
	p.enrollTotal = numStages
	p.mu.Unlock()

	// Claim device before operation
	if err := p.device.CallWithContext(ctx, fprintdDeviceIface+".Claim", 0, "mktdp").Err; err != nil {
		return fmt.Errorf("failed to claim device: %w", err)
	}

	// Start enrollment (pass username per device API)
	call := p.device.CallWithContext(ctx, fprintdDeviceIface+".EnrollStart", 0, username)
	if call.Err != nil {
		errStr := call.Err.Error()
		log.Printf("[mktdp] EnrollStart(username) failed: %v", errStr)
		if strings.Contains(errStr, "finger") || strings.Contains(errStr, "Invalid") {
			log.Printf("[mktdp] Retrying EnrollStart with finger '%s'", finger)
			alt := p.device.CallWithContext(ctx, fprintdDeviceIface+".EnrollStart", 0, finger)
			if alt.Err == nil {
				log.Printf("[mktdp] EnrollStart succeeded with finger arg")
			} else {
				return fmt.Errorf("failed to start enrollment (username then finger): %v; %w", errStr, alt.Err)
			}
		} else {
			return fmt.Errorf("failed to start enrollment: %w", call.Err)
		}
	}

	for {
		select {
		case <-ctx.Done():
			p.device.Call(fprintdDeviceIface+".EnrollStop", 0)
			return ctx.Err()
		case prog := <-p.enrollChan:
			prog.Username = username
			prog.Finger = finger
			prog.Total = numStages
			p.mu.RLock()
			prog.Stage = p.enrollStage
			p.mu.RUnlock()
			select {
			case progress <- prog:
			case <-ctx.Done():
				return ctx.Err()
			}
			if prog.Done {
				return nil
			}
		}
	}
}

func (p *linuxProvider) EnrollStop(ctx context.Context) error {
	p.mu.RLock()
	inProgress := p.currentOp.InProgress && p.currentOp.Type == "enroll"
	p.mu.RUnlock()
	if !inProgress {
		return errors.New("no enrollment in progress")
	}
	return p.device.CallWithContext(ctx, fprintdDeviceIface+".EnrollStop", 0).Err
}

func (p *linuxProvider) VerifyStart(ctx context.Context, username string, progress chan<- models.VerifyProgress) error {
	p.mu.Lock()
	if p.currentOp.InProgress {
		p.mu.Unlock()
		return errors.New("operation already in progress")
	}
	p.currentOp = &models.OperationStatus{
		InProgress: true,
		Type:       "verify",
		Username:   username,
		StartTime:  time.Now(),
	}
	p.verifyChan = make(chan models.VerifyProgress, 10)
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		p.currentOp.InProgress = false
		p.verifyChan = nil
		p.mu.Unlock()
		if p.device != nil {
			_ = p.device.Call(fprintdDeviceIface+".Release", 0)
		}
	}()

	if err := p.device.CallWithContext(ctx, fprintdDeviceIface+".Claim", 0, "mktdp").Err; err != nil {
		return fmt.Errorf("failed to claim device: %w", err)
	}

	call := p.device.CallWithContext(ctx, fprintdDeviceIface+".VerifyStart", 0, username)
	if call.Err != nil {
		return fmt.Errorf("failed to start verification: %w", call.Err)
	}

	for {
		select {
		case <-ctx.Done():
			p.device.Call(fprintdDeviceIface+".VerifyStop", 0)
			return ctx.Err()
		case prog := <-p.verifyChan:
			prog.Username = username
			select {
			case progress <- prog:
			case <-ctx.Done():
				return ctx.Err()
			}
			if prog.Done {
				return nil
			}
		}
	}
}

func (p *linuxProvider) VerifyStop(ctx context.Context) error {
	p.mu.RLock()
	inProgress := p.currentOp.InProgress && p.currentOp.Type == "verify"
	p.mu.RUnlock()
	if !inProgress {
		return errors.New("no verification in progress")
	}
	return p.device.CallWithContext(ctx, fprintdDeviceIface+".VerifyStop", 0).Err
}

func (p *linuxProvider) ListEnrolledFingers(ctx context.Context, username string) ([]string, error) {
	p.mu.RLock()
	if !p.initialized {
		p.mu.RUnlock()
		return nil, errors.New("provider not initialized")
	}
	device := p.device
	manager := p.manager
	p.mu.RUnlock()

	// Claim device for this operation where possible
	if err := device.CallWithContext(ctx, fprintdDeviceIface+".Claim", 0, "mktdp").Err; err != nil {
		log.Printf("[mktdp] Failed to claim device for ListEnrolledFingers: %v", err)
	}
	defer func() {
		_ = device.Call(fprintdDeviceIface+".Release", 0)
	}()

	var fingers []string
	// Try primary: with username
	call := device.CallWithContext(ctx, fprintdDeviceIface+".ListEnrolledFingers", 0, username)
	if call.Err == nil {
		if err := call.Store(&fingers); err == nil {
			return fingers, nil
		} else {
			log.Printf("[mktdp] failed to parse enrolled fingers (primary): %v", err)
		}
	} else {
		log.Printf("[mktdp] ListEnrolledFingers(%s) failed: %v", username, call.Err)
	}

	// Fallback 1: empty username
	if username != "" {
		log.Printf("[mktdp] Retrying ListEnrolledFingers with empty username")
		alt := device.CallWithContext(ctx, fprintdDeviceIface+".ListEnrolledFingers", 0, "")
		if alt.Err == nil {
			if err := alt.Store(&fingers); err == nil {
				return fingers, nil
			} else {
				log.Printf("[mktdp] failed to parse enrolled fingers (empty username): %v", err)
			}
		} else {
			log.Printf("[mktdp] ListEnrolledFingers(empty) failed: %v", alt.Err)
		}
	}

	// Fallback 2: Try to get the enrolled-fingers device property directly
	log.Printf("[mktdp] Attempting to read enrolled-fingers property from device")
	if prop, err := device.GetProperty(fprintdDeviceIface + ".enrolled-fingers"); err == nil {
		if strSlice, ok := prop.Value().([]string); ok {
			log.Printf("[mktdp] Found enrolled fingers via property: %v", strSlice)
			return strSlice, nil
		}
	} else {
		log.Printf("[mktdp] enrolled-fingers property failed: %v", err)
	}

	// Fallback 3: Some fprintd versions might have system-wide enrollments accessible via Manager
	log.Printf("[mktdp] Trying Manager.GetEnrolledFingers if available")
	managerCall := manager.CallWithContext(ctx, fprintdManagerIface+".GetEnrolledFingers", 0, username)
	if managerCall.Err == nil {
		if err := managerCall.Store(&fingers); err == nil && len(fingers) > 0 {
			log.Printf("[mktdp] Found enrolled fingers via Manager: %v", fingers)
			return fingers, nil
		}
	}

	// Final fallback: call external helper `fprintd-list <username>` if username provided
	log.Printf("[mktdp] WARNING: Could not retrieve enrolled fingers via device/manager; attempting fprintd-list fallback")
	if username != "" {
		cmd := exec.CommandContext(ctx, "fprintd-list", username)
		out, err := cmd.Output()
		if err == nil {
			scanner := bufio.NewScanner(strings.NewReader(string(out)))
			var res []string
			for scanner.Scan() {
				line := strings.TrimSpace(scanner.Text())
				if line != "" {
					res = append(res, line)
				}
			}
			if len(res) > 0 {
				log.Printf("[mktdp] Found enrolled fingers via fprintd-list for %s: %v", username, res)
				return res, nil
			}
		} else {
			log.Printf("[mktdp] fprintd-list failed: %v", err)
		}
	}

	// If all else fails, return empty list (graceful degradation)
	log.Printf("[mktdp] WARNING: Could not retrieve enrolled fingers list; fprintd may not support this operation for this device/version")
	return []string{}, nil
}

func (p *linuxProvider) DeleteEnrolledFinger(ctx context.Context, username, finger string) error {
	p.mu.RLock()
	if !p.initialized {
		p.mu.RUnlock()
		return errors.New("provider not initialized")
	}
	device := p.device
	p.mu.RUnlock()

	// Claim device for this operation
	if err := device.CallWithContext(ctx, fprintdDeviceIface+".Claim", 0, "mktdp").Err; err != nil {
		return fmt.Errorf("failed to claim device: %w", err)
	}
	defer func() {
		_ = device.Call(fprintdDeviceIface+".Release", 0)
	}()

	call := device.CallWithContext(ctx, fprintdDeviceIface+".DeleteEnrolledFinger", 0, finger)
	return call.Err
}

func (p *linuxProvider) GetDeviceInfo(ctx context.Context) (map[string]interface{}, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if !p.initialized {
		return nil, errors.New("provider not initialized")
	}
	info := map[string]interface{}{
		"device_path": string(p.devicePath),
	}
	properties := []string{"name", "scan-type", "num-enroll-stages", "finger-present", "finger-needed"}
	for _, prop := range properties {
		if val, err := p.device.GetProperty(fprintdDeviceIface + "." + prop); err == nil {
			info[prop] = val.Value()
		}
	}
	return info, nil
}

// -- Signal handling --

func (p *linuxProvider) listenSignals(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case sig := <-p.signalChan:
			if sig != nil {
				p.handleSignal(sig)
			}
		}
	}
}

func (p *linuxProvider) handleSignal(sig *dbus.Signal) {
	switch sig.Name {
	case fprintdDeviceIface + ".EnrollStatus":
		if len(sig.Body) < 2 || p.enrollChan == nil {
			return
		}
		status, _ := sig.Body[0].(string)
		done, _ := sig.Body[1].(bool)
		prog := models.EnrollProgress{
			Status:    status,
			Done:      done,
			Timestamp: time.Now(),
		}
		switch status {
		case "enroll-completed", "enroll-failed", "enroll-data-full", "enroll-disconnected":
			prog.Done = true
		}

		// Update tracked stage/total for clients
		p.mu.Lock()
		if status == "enroll-stage-passed" {
			if p.enrollStage < p.enrollTotal {
				p.enrollStage++
			}
		}
		if prog.Done {
			p.enrollStage = p.enrollTotal
		}
		stage := p.enrollStage
		total := p.enrollTotal
		p.mu.Unlock()
		log.Printf("[mktdp] EnrollStatus signal: status=%s done=%v oldStage=%d newStage=%d total=%d", status, done, stage, stage, total)
		prog.Stage = stage
		prog.Total = total

		select {
		case p.enrollChan <- prog:
		default:
		}

	case fprintdDeviceIface + ".VerifyStatus":
		if len(sig.Body) < 2 || p.verifyChan == nil {
			return
		}
		status, _ := sig.Body[0].(string)
		done, _ := sig.Body[1].(bool)
		prog := models.VerifyProgress{
			Status:    status,
			Done:      done,
			Timestamp: time.Now(),
		}
		switch status {
		case "verify-match":
			prog.Verified = true
			prog.Done = true
		case "verify-no-match":
			prog.Verified = false
			prog.Done = true
		}
		select {
		case p.verifyChan <- prog:
		default:
		}
	}
}

// Identify attempts to find a user by scanning a finger.
// fprintd does not natively support identification, so this always returns an error.
func (p *linuxProvider) Identify(ctx context.Context, progress chan<- models.VerifyProgress) (username, finger string, err error) {
	return "", "", errors.New("identify operation not supported on Linux/fprintd")
}
