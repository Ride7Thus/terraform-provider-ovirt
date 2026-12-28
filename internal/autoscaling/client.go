// Package autoscaling is a client of ovirt-autoscaling, the service that keeps groups of
// VMs at the capacity they need. It runs next to the engine and has users of its own API
// log in with their account of the engine.
package autoscaling

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrNotFound is what an Error for an object that does not exist is.
var ErrNotFound = errors.New("not found")

// Object is an object as the service answers it, and Fields are those of a request. The
// names are the ones of the API.
type (
	Object = map[string]interface{}
	Fields = map[string]interface{}
)

type Config struct {
	// URL is the address without the version of the API.
	URL                string
	Username, Password string
	TLS                *tls.Config
}

// Client logs in with the first request.
type Client struct {
	config Config
	http   http.Client

	mu    sync.Mutex
	token string
}

// URLOfEngine returns where the Apache of the engine serves ovirt-autoscaling.
func URLOfEngine(engine string) (string, error) {
	u, err := url.Parse(engine)
	if err != nil {
		return "", err
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/ovirt-autoscaling-api"}).String(), nil
}

func New(config Config) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = config.TLS
	config.URL = strings.TrimRight(config.URL, "/")
	// a new launch template version is checked in the engine
	return &Client{config: config, http: http.Client{Transport: transport, Timeout: 3 * time.Minute}}
}

// Error is an answer other than success.
type Error struct {
	Method, URL string
	Status      int
	// Detail is empty if the answer is not one of the service.
	Detail string
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("%s %s: %d %s, is ovirt-autoscaling installed and running there?",
			e.Method, e.URL, e.Status, http.StatusText(e.Status))
	}
	return fmt.Sprintf("ovirt-autoscaling: %s (%d)", e.Detail, e.Status)
}

// Is tells a missing object from a missing service, for which the web server or the
// service itself (an unknown path) answer 404 as well.
func (e *Error) Is(target error) bool {
	return target == ErrNotFound && e.Status == http.StatusNotFound && e.Detail != "" && e.Detail != "Not Found"
}

// Get reads an object, the path has the parts after the version of the API.
func (c *Client) Get(ctx context.Context, path ...string) (Object, error) {
	var object Object
	return object, c.do(ctx, http.MethodGet, path, nil, &object)
}

func (c *Client) List(ctx context.Context, path ...string) ([]Object, error) {
	var objects []Object
	return objects, c.do(ctx, http.MethodGet, path, nil, &objects)
}

func (c *Client) Create(ctx context.Context, fields Fields, path ...string) (Object, error) {
	var object Object
	return object, c.do(ctx, http.MethodPost, path, fields, &object)
}

// Update changes the given fields.
func (c *Client) Update(ctx context.Context, fields Fields, path ...string) (Object, error) {
	var object Object
	return object, c.do(ctx, http.MethodPatch, path, fields, &object)
}

// Put creates or replaces an object.
func (c *Client) Put(ctx context.Context, fields Fields, path ...string) (Object, error) {
	var object Object
	return object, c.do(ctx, http.MethodPut, path, fields, &object)
}

func (c *Client) Delete(ctx context.Context, path ...string) error {
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

func (c *Client) do(ctx context.Context, method string, path []string, in, out interface{}) error {
	escaped := make([]string, len(path))
	for i, part := range path {
		if part == "" {
			return fmt.Errorf("%s %s: a part of the path is empty", method, strings.Join(path, "/"))
		}
		escaped[i] = url.PathEscape(part)
	}
	address := c.config.URL + "/v2/" + strings.Join(escaped, "/")
	token, err := c.login(ctx, "")
	if err != nil {
		return err
	}
	err = c.send(ctx, method, address, token, in, out)
	var answer *Error
	if errors.As(err, &answer) && answer.Status == http.StatusUnauthorized {
		// the session has expired
		if token, err = c.login(ctx, token); err != nil {
			return err
		}
		err = c.send(ctx, method, address, token, in, out)
	}
	return err
}

// login returns the token, a new one if it is still the expired one.
func (c *Client) login(ctx context.Context, expired string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != expired {
		return c.token, nil
	}
	var answer struct {
		Token string `json:"token"`
	}
	err := c.send(ctx, http.MethodPost, c.config.URL+"/v2/tokens", "",
		Fields{"username": c.config.Username, "password": c.config.Password}, &answer)
	if err != nil {
		return "", fmt.Errorf("failed to log in: %w", err)
	}
	if answer.Token == "" {
		return "", fmt.Errorf("failed to log in: %s returned no token", c.config.URL)
	}
	c.token = answer.Token
	return c.token, nil
}

func (c *Client) send(ctx context.Context, method, address, token string, in, out interface{}) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if in != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, address, err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return &Error{Method: method, URL: address, Status: response.StatusCode, Detail: detail(data)}
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s: the answer is not one of ovirt-autoscaling: %w", method, address, err)
	}
	return nil
}

// detail returns the message of an error. For a request outside the schema it is a list
// with the place of every problem.
func detail(data []byte) string {
	var answer struct {
		Detail json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(data, &answer) != nil {
		return ""
	}
	var message string
	if json.Unmarshal(answer.Detail, &message) == nil {
		return message
	}
	var problems []struct {
		Loc []interface{} `json:"loc"`
		Msg string        `json:"msg"`
	}
	if json.Unmarshal(answer.Detail, &problems) != nil {
		return ""
	}
	messages := make([]string, 0, len(problems))
	for _, problem := range problems {
		var place []string
		for i, part := range problem.Loc {
			if i > 0 || part != "body" {
				place = append(place, fmt.Sprint(part))
			}
		}
		if len(place) > 0 {
			problem.Msg = strings.Join(place, ".") + ": " + problem.Msg
		}
		messages = append(messages, problem.Msg)
	}
	return strings.Join(messages, "; ")
}
