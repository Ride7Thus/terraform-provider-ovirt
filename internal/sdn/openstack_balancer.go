package sdn

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gophercloud/gophercloud/v2/openstack/loadbalancer/v2/listeners"
	"github.com/gophercloud/gophercloud/v2/openstack/loadbalancer/v2/loadbalancers"
	"github.com/gophercloud/gophercloud/v2/openstack/loadbalancer/v2/monitors"
	"github.com/gophercloud/gophercloud/v2/openstack/loadbalancer/v2/pools"
)

// The API has more objects than Backend: a listener passes connections to a pool, the
// pool has the members and a health monitor. Here every listener has a pool of its own.
// Changes are complete with the response, there is nothing to wait for.

func (b body) ToLoadBalancerCreateMap() (map[string]any, error)   { return b.in("loadbalancer") }
func (u update) ToLoadBalancerUpdateMap() (map[string]any, error) { return u.body.in("loadbalancer") }
func (b body) ToListenerCreateMap() (map[string]any, error)       { return b.in("listener") }
func (u update) ToListenerUpdateMap() (map[string]any, error)     { return u.body.in("listener") }
func (b body) ToMemberCreateMap() (map[string]any, error)         { return b.in("member") }
func (u update) ToMemberUpdateMap() (map[string]any, error)       { return u.body.in("member") }
func (b body) ToMonitorCreateMap() (map[string]any, error)        { return b.in("healthmonitor") }
func (u update) ToMonitorUpdateMap() (map[string]any, error)      { return u.body.in("healthmonitor") }

func (o *openStack) checkBalancer() error {
	if o.balancer == nil {
		return errors.New("the network provider has no load balancers")
	}
	return nil
}

type wireBalancer struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SubnetID    string `json:"vip_subnet_id"`
	IP          string `json:"vip_address"`
	PortID      string `json:"vip_port_id"`
}

func (w wireBalancer) balancer() LoadBalancer { return LoadBalancer(w) }

func extractBalancer(r extractor) (*LoadBalancer, error) {
	var w wireBalancer
	if err := r.ExtractIntoStructPtr(&w, "loadbalancer"); err != nil {
		return nil, translate(err)
	}
	balancer := w.balancer()
	return &balancer, nil
}

func (o *openStack) LoadBalancers(ctx context.Context) ([]LoadBalancer, error) {
	if err := o.checkBalancer(); err != nil {
		return nil, err
	}
	return list(ctx, loadbalancers.List(o.balancer, loadbalancers.ListOpts{}), "loadbalancers", wireBalancer.balancer)
}

func (o *openStack) LoadBalancer(ctx context.Context, id string) (*LoadBalancer, error) {
	if err := o.checkBalancer(); err != nil {
		return nil, err
	}
	return extractBalancer(loadbalancers.Get(ctx, o.balancer, id))
}

func (o *openStack) CreateLoadBalancer(ctx context.Context, balancer LoadBalancer) (*LoadBalancer, error) {
	if err := o.checkBalancer(); err != nil {
		return nil, err
	}
	b := body{"name": balancer.Name, "description": balancer.Description, "vip_subnet_id": balancer.SubnetID}
	if balancer.IP != "" {
		b["vip_address"] = balancer.IP
	}
	return extractBalancer(loadbalancers.Create(ctx, o.balancer, b))
}

func (o *openStack) UpdateLoadBalancer(ctx context.Context, balancer LoadBalancer) (*LoadBalancer, error) {
	if err := o.checkBalancer(); err != nil {
		return nil, err
	}
	return extractBalancer(loadbalancers.Update(ctx, o.balancer, balancer.ID,
		update{body{"name": balancer.Name, "description": balancer.Description}}))
}

func (o *openStack) DeleteLoadBalancer(ctx context.Context, id string) error {
	if err := o.checkBalancer(); err != nil {
		return err
	}
	return translate(loadbalancers.Delete(ctx, o.balancer, id, nil).ExtractErr())
}

type wireListener struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Protocol    string  `json:"protocol"`
	Port        int     `json:"protocol_port"`
	PoolID      *string `json:"default_pool_id"`
	Balancers   []struct {
		ID string `json:"id"`
	} `json:"loadbalancers"`
}

type wireMonitor struct {
	Delay     int `json:"delay"`
	Timeout   int `json:"timeout"`
	Healthy   int `json:"max_retries"`
	Unhealthy int `json:"max_retries_down"`
}

func monitorBody(check HealthCheck) body {
	return body{"delay": check.Interval, "timeout": check.Timeout, "max_retries": check.Healthy, "max_retries_down": check.Unhealthy}
}

func newMonitorBody(check HealthCheck, protocol string) body {
	b := monitorBody(check)
	b["type"] = "TCP"
	if protocol == UDP {
		b["type"] = "UDP-CONNECT"
	}
	return b
}

func (o *openStack) wireListener(ctx context.Context, id string) (*wireListener, error) {
	if err := o.checkBalancer(); err != nil {
		return nil, err
	}
	var w wireListener
	if err := listeners.Get(ctx, o.balancer, id).ExtractIntoStructPtr(&w, "listener"); err != nil {
		return nil, translate(err)
	}
	w.Protocol = strings.ToLower(w.Protocol)
	return &w, nil
}

// monitorID is empty if the pool has no health monitor.
func (o *openStack) monitorID(ctx context.Context, poolID string) (string, error) {
	var pool struct {
		MonitorID *string `json:"healthmonitor_id"`
	}
	if err := pools.Get(ctx, o.balancer, poolID).ExtractIntoStructPtr(&pool, "pool"); err != nil {
		return "", translate(err)
	}
	return value(pool.MonitorID), nil
}

func (o *openStack) Listener(ctx context.Context, id string) (*Listener, error) {
	w, err := o.wireListener(ctx, id)
	if err != nil {
		return nil, err
	}
	listener := &Listener{ID: w.ID, Name: w.Name, Description: w.Description, Protocol: w.Protocol, Port: w.Port}
	if len(w.Balancers) > 0 {
		listener.LoadBalancerID = w.Balancers[0].ID
	}
	if value(w.PoolID) == "" {
		return listener, nil
	}
	monitorID, err := o.monitorID(ctx, *w.PoolID)
	if err != nil || monitorID == "" {
		return listener, err
	}
	var monitor wireMonitor
	if err := monitors.Get(ctx, o.balancer, monitorID).ExtractIntoStructPtr(&monitor, "healthmonitor"); err != nil {
		return nil, translate(err)
	}
	listener.HealthCheck = &HealthCheck{monitor.Delay, monitor.Timeout, monitor.Healthy, monitor.Unhealthy}
	return listener, nil
}

// CreateListener creates the listener, its pool and the health monitor in one request.
func (o *openStack) CreateListener(ctx context.Context, listener Listener) (*Listener, error) {
	if err := o.checkBalancer(); err != nil {
		return nil, err
	}
	protocol := strings.ToUpper(listener.Protocol)
	pool := body{"name": listener.Name, "protocol": protocol, "lb_algorithm": "SOURCE_IP_PORT"}
	if listener.HealthCheck != nil {
		pool["healthmonitor"] = newMonitorBody(*listener.HealthCheck, listener.Protocol)
	}
	var created wireListener
	err := listeners.Create(ctx, o.balancer, body{
		"loadbalancer_id": listener.LoadBalancerID,
		"name":            listener.Name,
		"description":     listener.Description,
		"protocol":        protocol,
		"protocol_port":   listener.Port,
		"default_pool":    pool,
	}).ExtractIntoStructPtr(&created, "listener")
	if err != nil {
		return nil, translate(err)
	}
	listener.ID = created.ID
	return &listener, nil
}

func (o *openStack) UpdateListener(ctx context.Context, listener Listener) (*Listener, error) {
	w, err := o.wireListener(ctx, listener.ID)
	if err != nil {
		return nil, err
	}
	err = listeners.Update(ctx, o.balancer, listener.ID, update{body{"name": listener.Name, "description": listener.Description}}).Err
	if err != nil {
		return nil, translate(err)
	}
	if err := o.updateMonitor(ctx, value(w.PoolID), w.Protocol, listener.HealthCheck); err != nil {
		return nil, fmt.Errorf("health check: %w", err)
	}
	return o.Listener(ctx, listener.ID)
}

func (o *openStack) updateMonitor(ctx context.Context, poolID, protocol string, check *HealthCheck) error {
	if poolID == "" {
		if check == nil {
			return nil
		}
		return errNoPool
	}
	id, err := o.monitorID(ctx, poolID)
	switch {
	case err != nil:
		return err
	case check == nil && id == "":
		return nil
	case check == nil:
		return translate(monitors.Delete(ctx, o.balancer, id).ExtractErr())
	case id == "":
		b := newMonitorBody(*check, protocol)
		b["pool_id"] = poolID
		return translate(monitors.Create(ctx, o.balancer, b).Err)
	}
	return translate(monitors.Update(ctx, o.balancer, id, update{monitorBody(*check)}).Err)
}

// errNoPool can only happen to a listener somebody else has changed.
var errNoPool = errors.New("the listener has lost its pool, create it again")

func (o *openStack) DeleteListener(ctx context.Context, id string) error {
	w, err := o.wireListener(ctx, id)
	if err != nil {
		return err
	}
	// The pool first: after a failure the listener is still there for another attempt.
	if poolID := value(w.PoolID); poolID != "" {
		if err := translate(pools.Delete(ctx, o.balancer, poolID).ExtractErr()); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return translate(listeners.Delete(ctx, o.balancer, id).ExtractErr())
}

type wireMember struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Port     int    `json:"protocol_port"`
	SubnetID string `json:"subnet_id"`
	Enabled  bool   `json:"admin_state_up"`
}

func extractMember(r extractor, listenerID string) (*Member, error) {
	var w wireMember
	if err := r.ExtractIntoStructPtr(&w, "member"); err != nil {
		return nil, translate(err)
	}
	return &Member{ID: w.ID, ListenerID: listenerID, Name: w.Name, Address: w.Address, Port: w.Port, SubnetID: w.SubnetID, Enabled: w.Enabled}, nil
}

func (o *openStack) PoolID(ctx context.Context, listenerID string) (string, error) {
	pool, err := o.poolOfListener(ctx, listenerID)
	if errors.Is(err, errNoPool) {
		return "", fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return pool, err
}

func (o *openStack) poolOfListener(ctx context.Context, id string) (string, error) {
	w, err := o.wireListener(ctx, id)
	if err != nil {
		return "", err
	}
	if value(w.PoolID) == "" {
		return "", errNoPool
	}
	return *w.PoolID, nil
}

func (o *openStack) Member(ctx context.Context, listenerID, id string) (*Member, error) {
	pool, err := o.poolOfListener(ctx, listenerID)
	if errors.Is(err, errNoPool) {
		return nil, fmt.Errorf("member %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return extractMember(pools.GetMember(ctx, o.balancer, pool, id), listenerID)
}

func (o *openStack) CreateMember(ctx context.Context, member Member) (*Member, error) {
	pool, err := o.poolOfListener(ctx, member.ListenerID)
	if err != nil {
		return nil, err
	}
	b := body{"name": member.Name, "address": member.Address, "protocol_port": member.Port, "admin_state_up": member.Enabled}
	if member.SubnetID != "" {
		b["subnet_id"] = member.SubnetID
	}
	return extractMember(pools.CreateMember(ctx, o.balancer, pool, b), member.ListenerID)
}

func (o *openStack) UpdateMember(ctx context.Context, member Member) (*Member, error) {
	pool, err := o.poolOfListener(ctx, member.ListenerID)
	if err != nil {
		return nil, err
	}
	return extractMember(pools.UpdateMember(ctx, o.balancer, pool, member.ID,
		update{body{"name": member.Name, "admin_state_up": member.Enabled}}), member.ListenerID)
}

func (o *openStack) DeleteMember(ctx context.Context, listenerID, id string) error {
	pool, err := o.poolOfListener(ctx, listenerID)
	if errors.Is(err, errNoPool) {
		return fmt.Errorf("member %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return err
	}
	return translate(pools.DeleteMember(ctx, o.balancer, pool, id).ExtractErr())
}
