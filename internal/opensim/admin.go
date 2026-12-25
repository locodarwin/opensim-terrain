// Package opensim talks to running simulators through OpenSim's remote admin,
// which is XML-RPC over HTTP.
package opensim

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Admin is a simulator's remote admin.
type Admin struct {
	Address  string // http://host:port, the simulator's own HTTP port unless it is set otherwise
	Password string
}

// Error is what went wrong, in words for the person.
type Error struct{ msg string }

func (e Error) Error() string { return e.msg }

func problem(format string, a ...any) error { return Error{fmt.Sprintf(format, a...)} }

// ErrNoMethod means that the simulator answers, but not to this.
var ErrNoMethod = errors.New("the simulator doesn't allow that")

// How long a simulator may take: to answer, and to load or save a large map.
const (
	quick = 10 * time.Second
	slow  = 5 * time.Minute
)

// maxReply is far more than any answer.
const maxReply = 1 << 20

var client = &http.Client{
	Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true}, // OpenSim closes them anyway
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// CheckAddress tidies up the address of a simulator, or of this app.
func CheckAddress(s string) (string, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s != "" && !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", problem("an address looks like http://192.168.1.20:9000")
	}
	return s, nil
}

// Version says what the simulator runs.
func (a Admin) Version(ctx context.Context) (string, error) {
	r, err := a.call(ctx, quick, "admin_get_opensim_version", nil)
	return strings.TrimSpace(strings.TrimPrefix(r["version"], "Version:")), err
}

// People counts who is in a region. It fails if there is no such region.
func (a Admin) People(ctx context.Context, region string) (int, error) {
	r, err := a.call(ctx, quick, "admin_get_agent_count", map[string]string{"region_name": region})
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(r["count"])
	if err != nil {
		return 0, problem("the simulator's answer made no sense")
	}
	return n, nil
}

// Load has a region load a terrain file: a path on its own machine, or a link.
func (a Admin) Load(ctx context.Context, region, file string) error {
	_, err := a.call(ctx, slow, "admin_load_heightmap", map[string]string{"region_name": region, "filename": file})
	return err
}

// Save has a region save its terrain to a path on its own machine. OpenSim
// says that went well even if it couldn't write there.
func (a Admin) Save(ctx context.Context, region, file string) error {
	_, err := a.call(ctx, slow, "admin_save_heightmap", map[string]string{"region_name": region, "filename": file})
	return err
}

func (a Admin) call(ctx context.Context, limit time.Duration, method string, params map[string]string) (map[string]string, error) {
	var b bytes.Buffer
	b.WriteString(xml.Header + "<methodCall><methodName>" + method + "</methodName><params><param><value><struct>")
	member := func(name, value string) {
		b.WriteString("<member><name>" + name + "</name><value><string>")
		xml.EscapeText(&b, []byte(value))
		b.WriteString("</string></value></member>")
	}
	member("password", a.Password)
	for name, value := range params {
		member(name, value)
	}
	b.WriteString("</struct></value></param></params></methodCall>")

	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", a.Address+"/", &b)
	if err != nil {
		return nil, problem("%s isn't an address that can be used", a.Address)
	}
	req.Header.Set("Content-Type", "text/xml")
	res, err := client.Do(req)
	if err != nil {
		return nil, a.unreachable(ctx, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return nil, a.unreachable(ctx, err)
	}
	reply, err := parseReply(body)
	if err != nil || res.StatusCode != http.StatusOK {
		return nil, problem("something answers at %s, but it isn't a simulator's remote admin", a.Address)
	}
	if reply.fault != "" {
		if strings.Contains(reply.fault, "not found") {
			return nil, ErrNoMethod
		}
		return nil, problem("the simulator says: %s", reply.fault)
	}
	if v, said := reply.values["success"]; said && v != "1" && v != "true" {
		switch text := reply.values["error"]; text {
		case "wrong password":
			return nil, problem("the simulator says the password is wrong")
		case "not authorized":
			return nil, problem("the simulator doesn't take orders from this machine: add its address to access_ip_addresses under [RemoteAdmin]")
		case "":
			return nil, problem("the simulator said no, without a reason")
		default:
			return nil, problem("the simulator says: %s", text)
		}
	}
	return reply.values, nil
}

func (a Admin) unreachable(ctx context.Context, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return problem("%s took too long to answer", a.Address)
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, syscall.ECONNREFUSED):
		return problem("nothing answers at %s: is the simulator running?", a.Address)
	}
	return problem("%s can't be reached", a.Address)
}

type reply struct {
	values map[string]string
	fault  string
}

type xmlValue struct {
	Text  string   `xml:",chardata"`
	Inner []xmlAny `xml:",any"`
}

type xmlAny struct {
	XMLName xml.Name
	Text    string      `xml:",chardata"`
	Members []xmlMember `xml:"member"`
}

type xmlMember struct {
	Name  string   `xml:"name"`
	Value xmlValue `xml:"value"`
}

func (v xmlValue) String() string {
	if len(v.Inner) == 0 {
		return v.Text
	}
	return v.Inner[0].Text
}

func (v xmlValue) members() map[string]string {
	out := map[string]string{}
	if len(v.Inner) > 0 {
		for _, m := range v.Inner[0].Members {
			out[m.Name] = m.Value.String()
		}
	}
	return out
}

func parseReply(b []byte) (*reply, error) {
	var r struct {
		XMLName xml.Name  `xml:"methodResponse"`
		Value   *xmlValue `xml:"params>param>value"`
		Fault   *xmlValue `xml:"fault>value"`
	}
	if err := xml.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	switch {
	case r.Fault != nil:
		return &reply{fault: r.Fault.members()["faultString"] + " "}, nil
	case r.Value != nil:
		return &reply{values: r.Value.members()}, nil
	}
	return nil, errors.New("an empty reply")
}
