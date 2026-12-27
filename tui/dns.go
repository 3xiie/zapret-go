package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

var soundCloudHosts = []string{
	"soundcloud.com", "www.soundcloud.com", "m.soundcloud.com", "w.soundcloud.com",
	"api.soundcloud.com", "api-v2.soundcloud.com", "api-widget.soundcloud.com",
	"sndcdn.com", "a-v2.sndcdn.com", "style.sndcdn.com", "widget.sndcdn.com", "secure.sndcdn.com", "consent.sndcdn.com",
	"i1.sndcdn.com", "i2.sndcdn.com", "i3.sndcdn.com", "i4.sndcdn.com",
	"w1.sndcdn.com", "wave.sndcdn.com", "wis.sndcdn.com", "al.sndcdn.com", "va.sndcdn.com",
	"cf-media.sndcdn.com", "cf-preview-media.sndcdn.com", "cf-hls-media.sndcdn.com",
	"cf-hls-aac-media.sndcdn.com", "cf-hls-opus-media.sndcdn.com",
	"playback.media-streaming.soundcloud.cloud",
}
var youtubeHosts = []string{"youtube.com", "www.youtube.com", "i.ytimg.com"}
var thumbnailHosts = []string{"tr.rbxcdn.com", "t0.rbxcdn.com", "t1.rbxcdn.com", "t2.rbxcdn.com", "t3.rbxcdn.com", "t4.rbxcdn.com", "t5.rbxcdn.com", "t6.rbxcdn.com", "t7.rbxcdn.com"}
var robloxHosts = slices.Concat(thumbnailHosts, []string{
	"images.rbxcdn.com", "static.rbxcdn.com", "css.rbxcdn.com", "js.rbxcdn.com", "cdn.foundation.roblox.com",
})
var dnsTargets = slices.Concat(youtubeHosts, robloxHosts, soundCloudHosts)

const quad9 = 0

var dnsProviders = []struct{ name, host, ip string }{
	{"Quad9", "dns.quad9.net", "9.9.9.9"},
	{"Cloudflare", "cloudflare-dns.com", "1.1.1.1"},
	{"Google", "dns.google", "8.8.8.8"},
	{"AdGuard", "dns.adguard-dns.com", "94.140.14.14"},
}

// Keep the URL hostname for SNI and certificate verification. Never follow a
// redirect on a connection pinned to the original host's address.
func dnsClient(ip string) *http.Client {
	t := &http.Transport{ForceAttemptHTTP2: true, DisableKeepAlives: true}
	if ip != "" {
		t.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort(ip, "443"))
		}
	}
	return &http.Client{Transport: t, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func queryDNS(host string, index int, client *http.Client) []string {
	provider := dnsProviders[index]
	q := dnsmessage.Question{Name: dnsmessage.MustNewName(host + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	msg := dnsmessage.Message{Header: dnsmessage.Header{RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	packet, err := msg.Pack()
	if err != nil {
		return nil
	}
	endpoint := "https://" + provider.host + "/dns-query?dns=" + base64.RawURLEncoding.EncodeToString(packet)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/dns-message")
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil || len(data) > 65535 {
		return nil
	}
	var reply dnsmessage.Message
	if reply.Unpack(data) != nil || !reply.Response || reply.Truncated || reply.RCode != dnsmessage.RCodeSuccess || len(reply.Questions) != 1 || reply.Questions[0] != q {
		return nil
	}
	var ips []string
	for _, answer := range reply.Answers {
		if a, ok := answer.Body.(*dnsmessage.AResource); ok {
			ip := netip.AddrFrom4(a.A).String()
			if publicIPv4(ip) {
				ips = append(ips, ip)
			}
		}
	}
	return ips
}

var specialIPv4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func publicIPv4(ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil || !a.Is4() || !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, prefix := range specialIPv4 {
		if prefix.Contains(a) {
			return false
		}
	}
	return true
}

// Use the full probe budget for Quad9 when it is the only resolver.
func bestDNS(answers [][]string, probe func(string) time.Duration) string {
	seen := map[string]bool{}
	type result struct {
		ip      string
		elapsed time.Duration
	}
	limit := 2
	if len(answers) == 1 {
		limit = 8
	}
	results := make(chan result, limit*len(answers))
	for _, ips := range answers {
		added := 0
		for _, i := range rand.Perm(len(ips)) {
			ip := ips[i]
			if seen[ip] || !publicIPv4(ip) {
				continue
			}
			seen[ip] = true
			go func() { results <- result{ip, probe(ip)} }()
			added++
			if added == limit {
				break
			}
		}
	}
	var best result
	for range len(seen) {
		r := <-results
		if r.elapsed > 0 && (best.ip == "" || r.elapsed < best.elapsed) {
			best = r
		}
	}
	return best.ip
}

func thumbnailURLs(client *http.Client) map[string]string {
	const api = "https://thumbnails.roblox.com/v1/games/icons?universeIds=994732206,920587237,383310974,1686885941,245662005,286090429,651614172,2023685992,1584286814&size=512x512&format=Png&isCircular=false"
	// Public thumbnail paths still require a successful PNG download if the API is down.
	images := map[string]string{
		"images.rbxcdn.com": "https://images.rbxcdn.com/905bd722ee0a6ceda3caacde54c0b081.png",
		"tr.rbxcdn.com":     "https://tr.rbxcdn.com/30DAY-AvatarHeadshot-310966282D3529E36976BF6B07B1DC90-Png/150/150/AvatarHeadshot/Png/noFilter",
		"t5.rbxcdn.com":     "https://t5.rbxcdn.com/180DAY-26de3a6f3be928df6691f27dc32575c9",
		"t7.rbxcdn.com":     "https://t7.rbxcdn.com/180DAY-88edbd4c22e4a1b7ef17bb94d78ebde1",
	}
	for _, ip := range queryDNS("thumbnails.roblox.com", quad9, client) {
		resp, err := dnsClient(ip).Get(api)
		if err != nil {
			continue
		}
		var reply struct {
			Data []struct{ ImageURL, State string }
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&reply)
		resp.Body.Close()
		if resp.StatusCode != 200 || err != nil {
			continue
		}
		for _, item := range reply.Data {
			u, err := url.Parse(item.ImageURL)
			if err == nil && item.State == "Completed" && u.Scheme == "https" && u.User == nil && slices.Contains(thumbnailHosts, u.Host) && len(u.Path) > 1 {
				images[u.Host] = u.String()
			}
		}
		break
	}
	return images
}

// CDN roots often require a signed object path. HEAD verifies connectivity
// and the certificate only, without requesting media or account data.
func soundCloudEndpoint(host string, status int) bool {
	if !slices.Contains(soundCloudHosts, host) {
		return false
	}
	switch host {
	case "soundcloud.com", "m.soundcloud.com":
		return status == 200
	case "www.soundcloud.com", "sndcdn.com":
		return status == 200 || status == 301 || status == 302 || status == 308
	default:
		return status == 200 || status == 204 || status == 401 || status == 403 || status == 404 || status == 405
	}
}

func verifyDNS(host, target, ip string) time.Duration {
	start := time.Now()
	if slices.Contains(soundCloudHosts, host) || slices.Contains(robloxHosts, host) && target == "https://"+host+"/" {
		resp, err := dnsClient(ip).Head(target)
		if err != nil {
			return 0
		}
		defer resp.Body.Close()
		if slices.Contains(robloxHosts, host) {
			if !slices.Contains([]int{200, 403, 404}, resp.StatusCode) {
				return 0
			}
		} else if !soundCloudEndpoint(host, resp.StatusCode) {
			return 0
		}
		return time.Since(start)
	}
	resp, err := dnsClient(ip).Get(target)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	switch host {
	case "youtube.com":
		next, err := resp.Location()
		if resp.StatusCode/100 != 3 || err != nil || next.Scheme != "https" || next.Host != "www.youtube.com" {
			return 0
		}
	case "www.youtube.com":
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			return 0
		}
	case "i.ytimg.com":
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/jpeg") {
			return 0
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil || !bytes.HasSuffix(data, []byte{0xff, 0xd9}) {
			return 0
		}
		if _, err = jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
			return 0
		}
	default:
		if !slices.Contains(robloxHosts, host) {
			return 0
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil || resp.StatusCode != 200 || !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) || !bytes.HasSuffix(data, []byte("IEND\xaeB`\x82")) {
			return 0
		}
	}
	return time.Since(start)
}

func checkDNSHost(host string, clients []*http.Client, images map[string]string) (string, string) {
	roblox := slices.Contains(robloxHosts, host)
	if roblox {
		clients = clients[quad9 : quad9+1]
	}
	answers := make([][]string, len(clients))
	var wg sync.WaitGroup
	for i := range clients {
		wg.Go(func() { answers[i] = queryDNS(host, i, clients[i]) })
	}
	target := "https://" + host + "/"
	method := "HTTPS"
	if roblox && images[host] != "" {
		target, method = images[host], "PNG"
	} else if roblox || slices.Contains(soundCloudHosts, host) {
		method = "HEAD"
	} else if host == "i.ytimg.com" {
		target = "https://i.ytimg.com/vi/aqz-KE-bpKQ/hqdefault.jpg"
		method = "JPEG"
	}
	wg.Wait()
	if !slices.ContainsFunc(answers, func(ips []string) bool { return len(ips) > 0 }) {
		return "", tr("No IPv4 response")
	}
	ip := bestDNS(answers, func(ip string) time.Duration { return verifyDNS(host, target, ip) })
	if ip == "" {
		return "", method + tr(" check failed")
	}
	return ip, method
}

func dnsCLI(action string, ips map[string]string) error {
	if action == "dns-check" || action == "dns-apply" {
		fmt.Println(tr("Checking HTTPS · Roblox: Quad9 only"))
		var report string
		ips, report = checkDNS()
		fmt.Print(report)
		if len(ips) == 0 {
			return errors.New(tr("No verified addresses; hosts unchanged"))
		}
		if action == "dns-check" {
			return nil
		}
	}
	report, err := editDNSHosts(systemHostsPath(), ips, action == "dns-clear")
	fmt.Println(report)
	return err
}

func checkDNS() (map[string]string, string) {
	clients := make([]*http.Client, len(dnsProviders))
	for i, p := range dnsProviders {
		clients[i] = dnsClient(p.ip)
		clients[i].Transport.(*http.Transport).DisableKeepAlives = false
		defer clients[i].CloseIdleConnections()
	}
	images := thumbnailURLs(clients[quad9])
	// Limit simultaneous probes, and keep the report in menu order.
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	ips, reports := make([]string, len(dnsTargets)), make([]string, len(dnsTargets))
	for i, host := range dnsTargets {
		slots <- struct{}{}
		wg.Go(func() { defer func() { <-slots }(); ips[i], reports[i] = checkDNSHost(host, clients, images) })
	}
	wg.Wait()
	selected := map[string]string{}
	for i, ip := range ips {
		if ip != "" {
			selected[dnsTargets[i]] = ip
		}
	}
	var report strings.Builder
	fmt.Fprintf(&report, tr("Verified: %d/%d\n"), len(selected), len(dnsTargets))
	groups := []struct {
		name  string
		hosts []string
	}{{"YouTube", youtubeHosts}, {"Roblox · Quad9", robloxHosts}, {"SoundCloud", soundCloudHosts}}
	for _, group := range groups {
		n := 0
		for _, host := range group.hosts {
			if selected[host] != "" {
				n++
			}
		}
		fmt.Fprintf(&report, "%s: %d/%d\n", group.name, n, len(group.hosts))
	}
	fmt.Fprintln(&report, tr("HEAD checks connectivity only."))
	if len(selected) > 0 {
		if old, err := os.ReadFile(systemHostsPath()); err == nil {
			_, preview := dnsHostsText(string(old), selected, false)
			report.WriteString(preview)
		}
		fmt.Fprintln(&report, tr("Saving replaces all zapret-go entries, including failed domains. Manual entries stay."))
	} else {
		fmt.Fprintln(&report, tr("No verified addresses; hosts unchanged"))
	}
	for i, host := range dnsTargets {
		if ips[i] == "" {
			fmt.Fprintf(&report, "! %s · %s\n", host, reports[i])
		}
	}
	i := 0
	for _, group := range groups {
		fmt.Fprintf(&report, "\n%s\n", group.name)
		for _, host := range group.hosts {
			if ips[i] != "" {
				fmt.Fprintf(&report, "  %s → %s · %s\n", host, ips[i], reports[i])
			}
			i++
		}
	}
	return selected, report.String()
}
