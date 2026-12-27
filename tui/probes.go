package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const suiteURL = "https://hyperion-cs.github.io/dpi-checkers/ru/tcp-16-20/suite.v2.json"

var protocols = []struct {
	name  string
	flags []string
}{
	{"HTTP", []string{"--http1.1"}}, {"TLS1.2", []string{"--tlsv1.2", "--tls-max", "1.2"}}, {"TLS1.3", []string{"--tlsv1.3", "--tls-max", "1.3"}},
}

type endpoint struct{ name, address, ping string }

var hostPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$`)

func addUserTargets(list []endpoint) ([]endpoint, error) {
	data, err := os.ReadFile("lists/list-general-user.txt")
	if os.IsNotExist(err) {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(list))
	for _, e := range list {
		seen[strings.ToLower(strings.TrimSuffix(e.ping, "."))] = true
	}
	for i, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		host := strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if host == "" {
			continue
		}
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		if !hostPattern.MatchString(host) {
			return nil, fmt.Errorf(tr("lists/list-general-user.txt:%d — invalid host"), i+1)
		}
		if seen[host] {
			continue
		}
		seen[host] = true
		list = append(list, endpoint{"User:" + host, "https://" + host, host})
	}
	return list, nil
}

func targets(ctx context.Context, dpi bool) ([]endpoint, error) {
	var list []endpoint
	if dpi {
		type entry struct{ Host string }
		entries := []entry{{os.Getenv("MONITOR_HOST")}}
		if entries[0].Host == "" {
			data, err := exec.CommandContext(ctx, "curl", "-q", "--noproxy", "*", "-fsS", "-m", "5", "--max-filesize", "524288", suiteURL).Output()
			if err != nil {
				return nil, fmt.Errorf(tr("DPI list: %w"), err)
			}
			if err = json.Unmarshal(data, &entries); err != nil {
				return nil, err
			}
		}
		for _, e := range entries {
			if !hostPattern.MatchString(e.Host) {
				return nil, errors.New(tr("Invalid DPI host"))
			}
			list = append(list, endpoint{e.Host, "https://" + e.Host, ""})
		}
	} else {
		data, err := os.ReadFile("scripts/targets.txt")
		if err != nil {
			return nil, err
		}
		for i, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, v, _ := strings.Cut(line, "=")
			e := endpoint{name: strings.TrimSpace(key)}
			v = strings.Trim(strings.TrimSpace(v), `"`)
			if strings.HasPrefix(v, "PING:") {
				e.ping = v[5:]
			} else if u, err := url.Parse(v); err == nil && u.Scheme == "https" {
				e.address = v
				e.ping = u.Hostname()
			}
			if e.name == "" || !hostPattern.MatchString(e.ping) {
				return nil, fmt.Errorf(tr("scripts/targets.txt:%d — invalid host"), i+1)
			}
			list = append(list, e)
		}
		list, err = addUserTargets(list)
		if err != nil {
			return nil, err
		}
	}
	if len(list) == 0 {
		return nil, errors.New(tr("No test targets"))
	}
	return list, nil
}

type counts struct {
	ok, total [4]int
	blocked   int
}

func (c counts) score() int { return c.ok[0] + c.ok[1] + c.ok[2] }
func (c *counts) add(other counts) {
	for i := range c.ok {
		c.ok[i] += other.ok[i]
		c.total[i] += other.total[i]
	}
	c.blocked += other.blocked
}
func verdict(exit int, out string, dpi bool) string {
	var code, up, down int
	var seconds float64
	n, _ := fmt.Sscan(out, &code, &up, &down, &seconds)
	switch exit {
	case 0:
		if n == 4 && code > 0 {
			return "OK"
		}
	case 2, 4, 35:
		return "UNSUPPORTED"
	case 6, 51, 60, 77:
		return "DNS/SSL"
	case 28:
		if dpi && up > 0 && down == 0 && seconds >= 5 {
			return "LIKELY_BLOCKED"
		}
	}
	return "FAIL"
}

var pingTime = regexp.MustCompile(`time[=<]([0-9.]+)`)

type observation struct {
	counts
	line string
}

func probe(ctx context.Context, e endpoint, payload []byte) observation {
	r := observation{line: e.name}
	dpi := payload != nil
	if e.address != "" {
		args := []string{"-q", "--noproxy", "*", "--proto", "=https", "-sS", "-o", os.DevNull, "-w", "%{http_code} %{size_upload} %{size_download} %{time_total}"}
		if runtime.GOOS == "windows" && os.Getenv("CURL_CA_BUNDLE") != "" {
			args = append(args, "--cacert", os.Getenv("CURL_CA_BUNDLE"))
		}
		if dpi {
			args = append(args, "-m", "5", "--connect-timeout", "3", "--range", "0-65535", "--data-binary", "@-")
		} else {
			args = append(args, "-m", "4", "--connect-timeout", "2", "-I")
		}
		for i, p := range protocols {
			if ctx.Err() != nil {
				return r
			}
			cmd := exec.CommandContext(ctx, "curl", append(append(args, p.flags...), "--", e.address)...)
			if dpi {
				cmd.Stdin = bytes.NewReader(payload)
			}
			data, runErr := cmd.Output()
			exit := 1
			if cmd.ProcessState != nil {
				exit = cmd.ProcessState.ExitCode()
			}
			if runErr != nil && cmd.ProcessState == nil {
				runErr = fmt.Errorf("curl did not start: %w", runErr)
			}
			s := verdict(exit, string(data), dpi)
			r.total[i]++
			if s == "OK" {
				r.ok[i]++
			}
			if s == "LIKELY_BLOCKED" {
				r.blocked++
			}
			r.line += fmt.Sprintf("   %s:%s (%s)", p.name, s, data)
		}
	}
	if e.ping != "" && ctx.Err() == nil {
		c, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		args := []string{"-n", "-c1", "-W1", "--", e.ping}
		if runtime.GOOS == "windows" {
			args = []string{"-n", "1", "-w", "1000", e.ping}
		}
		cmd := exec.CommandContext(c, "ping", args...)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		out, err := cmd.Output()
		r.total[3]++
		s := "FAIL"
		// Windows ping can exit successfully on an ICMP unreachable response.
		if err == nil && (runtime.GOOS != "windows" || bytes.Contains(out, []byte("TTL="))) {
			r.ok[3]++
			s = "OK"
			if m := pingTime.FindSubmatch(out); m != nil {
				s = string(m[1]) + " ms"
			}
		}
		r.line += "   ping:" + s
	}
	return r
}
