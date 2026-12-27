package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

type dnsTestTransport func(*http.Request) (*http.Response, error)

func TestDownloadedIPSet(t *testing.T) {
	if err := validateIPSet("# hosts\r\n8.8.8.8 # test\r\n2001:db8::/32\n1.1.1.2/24"); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"# empty", "8.8.8.8\n<html>", "1.1.1.1/33", "fe80::1%eth0"} {
		if validateIPSet(value) == nil {
			t.Fatal(value)
		}
	}
}

func (f dnsTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRobloxQuad9Only(t *testing.T) {
	clients := make([]*http.Client, len(dnsProviders))
	requests := make(chan string, 64)
	for i := range clients {
		clients[i] = &http.Client{Transport: dnsTestTransport(func(r *http.Request) (*http.Response, error) {
			requests <- r.URL.Hostname()
			return nil, errors.New("offline")
		})}
	}
	images := thumbnailURLs(clients[quad9])
	if !strings.HasPrefix(images["images.rbxcdn.com"], "https://images.rbxcdn.com/") {
		t.Fatal("missing Roblox site PNG probe")
	}
	for _, host := range []string{"images.rbxcdn.com", "static.rbxcdn.com", "css.rbxcdn.com", "js.rbxcdn.com", "cdn.foundation.roblox.com"} {
		if !slices.Contains(robloxHosts, host) {
			t.Fatal(host)
		}
	}
	for _, host := range robloxHosts {
		if ip, _ := checkDNSHost(host, clients, images); ip != "" {
			t.Fatal(host, ip)
		}
	}
	close(requests)
	if len(requests) != len(robloxHosts)+1 {
		t.Fatal(len(requests))
	}
	for host := range requests {
		if host != "dns.quad9.net" {
			t.Fatal(host)
		}
	}
}

func TestHostsCheckScreen(t *testing.T) {
	m := newModel([]setting{{values: []string{"general"}}})
	m.goTo(diagnostics)
	m.Update(hostsChecked{map[string]string{"tr.rbxcdn.com": "1.1.1.1"}, "report"})
	if !strings.Contains(m.screen().help, "hosts") {
		t.Fatal(m.screen())
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}); cmd == nil || !m.busy {
		t.Fatal("missing save action")
	}
	m.Update(output{body: "saved"})
	if len(m.checkedHosts) != 0 {
		t.Fatal("stale result")
	}
	m.Update(hostsChecked{nil, "offline"})
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}); cmd != nil || m.busy {
		t.Fatal("empty result can be saved")
	}
}

func TestDNSMediaTargets(t *testing.T) {
	ips := map[string]string{}
	for _, host := range []string{"i.ytimg.com", "soundcloud.com", "api-v2.soundcloud.com", "a-v2.sndcdn.com", "i1.sndcdn.com", "wave.sndcdn.com", "cf-hls-aac-media.sndcdn.com", "cf-preview-media.sndcdn.com", "playback.media-streaming.soundcloud.cloud"} {
		if !slices.Contains(dnsTargets, host) {
			t.Fatal(host)
		}
		ips[host] = "1.1.1.1"
	}
	text, _ := dnsHostsText("", ips, false)
	if strings.Count(text, dnsTag) != len(ips) {
		t.Fatal(text)
	}
	if cleared, _ := dnsHostsText(text, nil, true); cleared != "" {
		t.Fatal(cleared)
	}
	if !soundCloudEndpoint("i1.sndcdn.com", 404) || !soundCloudEndpoint("api-v2.soundcloud.com", 401) || soundCloudEndpoint("soundcloud.com", 403) || soundCloudEndpoint("i1.sndcdn.com", 503) || soundCloudEndpoint("unrelated.example", 200) {
		t.Fatal("unexpected endpoint status")
	}
}

func TestDNSCandidates(t *testing.T) {
	answers := [][]string{nil, {"127.0.0.1", "10.2.3.4", "169.254.1.1", "100.64.1.1", "192.0.2.1", "::1", "8.8.8.8"}, {"8.8.8.8", "1.1.1.1"}, {"9.9.9.9"}}
	got := bestDNS(answers, func(ip string) time.Duration { return map[string]time.Duration{"9.9.9.9": 5, "1.1.1.1": 2}[ip] })
	if got != "1.1.1.1" {
		t.Fatal(got)
	}
	if got := bestDNS(answers, func(ip string) time.Duration { return 0 }); got != "" {
		t.Fatal(got)
	}
	if got := bestDNS([][]string{nil, nil, nil, {"9.9.9.9"}}, func(string) time.Duration { return 1 }); got != "9.9.9.9" {
		t.Fatal(got)
	}
	for _, ip := range answers[1][:6] {
		if publicIPv4(ip) {
			t.Fatal(ip)
		}
	}
}

func TestDNSTemporaryRows(t *testing.T) {
	old := "1.1.1.1 youtube.com www.youtube.com # zapret-youtube-temp-123\n2.2.2.2 tr.rbxcdn.com # zapret-roblox-temp-456\n"
	if got, _ := dnsHostsText(old, nil, true); got != old {
		t.Fatal(got)
	}
	ips := map[string]string{"youtube.com": "8.8.8.8", "tr.rbxcdn.com": "9.9.9.9"}
	next, _ := dnsHostsText(old, ips, false)
	if !strings.HasPrefix(next, strings.Split(old, "\n")[0]+"\n") || strings.Contains(next, "2.2.2.2") || !strings.Contains(next, "9.9.9.9 tr.rbxcdn.com") {
		t.Fatal(next)
	}
	ips["www.youtube.com"] = "8.8.4.4"
	next, _ = dnsHostsText(next, ips, false)
	if strings.Contains(next, "-temp-") || strings.Count(next, dnsTag) != 3 {
		t.Fatal(next)
	}
}

func TestHostsCRLF(t *testing.T) {
	old := "\ufeff# keep\r\n127.0.0.1 YOUTUBE.COM\r\n"
	ips := map[string]string{"youtube.com": "1.1.1.1", "www.youtube.com": "8.8.8.8"}
	got, _ := dnsHostsText(old, ips, false)
	if got != old+"8.8.8.8 www.youtube.com"+dnsTag+"\r\n" {
		t.Fatalf("%q", got)
	}
	if again, _ := dnsHostsText(got, ips, false); again != got {
		t.Fatal(again)
	}
	if cleared, _ := dnsHostsText(got, nil, true); cleared != old {
		t.Fatal(cleared)
	}
}

func TestDNSHosts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	old := "# mine\n127.0.0.1 localhost YOUTUBE.COM. # alias\n1.2.3.4 other.example\n"
	if err := os.WriteFile(path, []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	apply := func(ips map[string]string, clear bool) string {
		t.Helper()
		if _, err := editDNSHosts(path, ips, clear); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ips := map[string]string{"youtube.com": "9.9.9.9", "www.youtube.com": "1.1.1.1", "tr.rbxcdn.com": "8.8.8.8"}
	first := apply(ips, false)
	if !strings.HasPrefix(first, old) || strings.Contains(first, "9.9.9.9") || !strings.Contains(first, "1.1.1.1 www.youtube.com") || apply(ips, false) != first {
		t.Fatal(first)
	}
	next := apply(map[string]string{"www.youtube.com": "4.4.4.4"}, false)
	if strings.Contains(next, "1.1.1.1") || strings.Contains(next, "8.8.8.8 tr.rbxcdn.com") || !strings.Contains(next, "4.4.4.4 www.youtube.com") {
		t.Fatal(next)
	}
	for _, invalid := range []map[string]string{nil, {"bad.example": "8.8.8.8"}, {"tr.rbxcdn.com": "127.0.0.1"}} {
		if _, err := editDNSHosts(path, invalid, false); err == nil {
			t.Fatal(invalid)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != next {
			t.Fatal(err, string(data))
		}
	}
	if got := apply(nil, true); got != old {
		t.Fatal(got)
	}
	if err := os.Link(path, path+".hard"); err != nil {
		t.Fatal(err)
	}
	if _, err := editDNSHosts(path, ips, false); err == nil {
		t.Fatal("accepted hard link")
	}
	if err := os.Remove(path + ".hard"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, path+".link"); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	if _, err := editDNSHosts(path+".link", ips, false); err == nil {
		t.Fatal("accepted symlink")
	}
}
