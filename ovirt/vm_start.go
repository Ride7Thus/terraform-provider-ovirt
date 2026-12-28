package ovirt

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

// The status of a VM does not tell if its start has failed: it is down, as it was
// before. The engine reports the failure and its reason in events.
const (
	// eventRunVMFailed is final, there is no other host to try.
	eventRunVMFailed = 54
	eventVMDown      = 61
	// eventVMDownError has the reason, for a failed start as well.
	eventVMDownError = 119
	// eventRunVMFailedOnHost can be followed by an attempt on another host.
	eventRunVMFailedOnHost = 151
)

// vmDownGrace is how long a VM has to stay down after it went down without a failed
// start, for example because the guest powered off. A highly available VM comes back.
const vmDownGrace = 30 * time.Second

// startVM sends the request to start the VM and waits until it is up.
func startVM(ctx context.Context, conn *ovirtsdk4.Connection, vmID string, request *ovirtsdk4.VmServiceStartRequest, timeout time.Duration) error {
	watch := vmStartWatch{conn: conn, vmID: vmID, grace: vmDownGrace}
	last, err := lastEventIndex(conn)
	if err != nil {
		// a user may not be allowed to read events
		log.Printf("[WARN] Failed to read the events of the engine, a failed start of VM (%s) will end with a timeout: %s", vmID, err)
	} else {
		watch.after = &last
	}
	if _, err := request.Send(); err != nil {
		return fmt.Errorf("failed to start VM (%s): %w", vmID, err)
	}
	log.Printf("[DEBUG] Wait for VM (%s) status to become up", vmID)
	upStateConf := &retry.StateChangeConf{
		Target:     []string{string(ovirtsdk4.VMSTATUS_UP)},
		Refresh:    watch.refresh,
		Timeout:    timeout,
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}
	if _, err := upStateConf.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("error waiting for VM (%s) to be up: %w", vmID, err)
	}
	return nil
}

// ensureVMUp starts the VM if it is not up.
func ensureVMUp(ctx context.Context, conn *ovirtsdk4.Connection, vmID string, timeout time.Duration) error {
	vmService := conn.SystemService().VmsService().VmService(vmID)
	resp, err := vmService.Get().Send()
	if err != nil {
		return fmt.Errorf("error getting VM (%s): %w", vmID, err)
	}
	if resp.MustVm().MustStatus() == ovirtsdk4.VMSTATUS_UP {
		return nil
	}
	return startVM(ctx, conn, vmID, vmService.Start(), timeout)
}

type vmStartWatch struct {
	conn *ovirtsdk4.Connection
	vmID string
	// after is the last event before the start, nil if events can not be read.
	after     *int64
	grace     time.Duration
	downSince time.Time
}

// refresh is a retry.StateRefreshFunc that fails if the VM is not going to be up.
func (w *vmStartWatch) refresh() (interface{}, string, error) {
	vm, status, err := VMStateRefreshFunc(w.conn, w.vmID)()
	if err != nil || status != string(ovirtsdk4.VMSTATUS_DOWN) || w.after == nil {
		w.downSince = time.Time{}
		return vm, status, err
	}
	resp, err := w.conn.SystemService().EventsService().List().From(*w.after).Send()
	if err != nil {
		log.Printf("[WARN] Failed to read the events of VM (%s): %s", w.vmID, err)
		return vm, status, nil
	}
	failed, stopped, reason := vmStartFailure(resp.MustEvents().Slice(), w.vmID, *w.after)
	if stopped && w.downSince.IsZero() {
		w.downSince = time.Now()
	} else if !stopped {
		w.downSince = time.Time{}
	}
	if failed || stopped && time.Since(w.downSince) >= w.grace {
		return vm, status, errors.New(reason)
	}
	return vm, status, nil
}

// vmStartFailure looks for the events of the VM after the given one. The start has
// failed, or the VM was running and has stopped again.
func vmStartFailure(events []*ovirtsdk4.Event, vmID string, after int64) (failed, stopped bool, reason string) {
	index := func(event *ovirtsdk4.Event) int64 {
		i, _ := event.Index()
		return i
	}
	events = slices.DeleteFunc(slices.Clone(events), func(event *ovirtsdk4.Event) bool {
		vm, ok := event.Vm()
		if !ok || index(event) <= after {
			return true
		}
		id, _ := vm.Id()
		return id != vmID
	})
	slices.SortFunc(events, func(a, b *ovirtsdk4.Event) int { return int(index(a) - index(b)) })

	var reasons []string
	for _, event := range events {
		code, _ := event.Code()
		description, _ := event.Description()
		switch code {
		case eventVMDown, eventVMDownError:
			stopped = true
			// the same one from every host
			if !slices.Contains(reasons, description) {
				reasons = append(reasons, description)
			}
		case eventRunVMFailedOnHost:
			stopped = false
		case eventRunVMFailed:
			failed = true
			if len(reasons) == 0 {
				reasons = append(reasons, description)
			}
		}
	}
	return failed, stopped, strings.Join(reasons, "; ")
}

func lastEventIndex(conn *ovirtsdk4.Connection) (int64, error) {
	resp, err := conn.SystemService().EventsService().List().Max(1).Send()
	if err != nil {
		return 0, err
	}
	for _, event := range resp.MustEvents().Slice() {
		if index, ok := event.Index(); ok {
			return index, nil
		}
	}
	return 0, nil
}
