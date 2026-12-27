package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

const dnsTag = " # zapret-go:dns"

// Migrate the earlier two-hour workaround only on explicit apply, and only
// when every name sharing that row has passed the new HTTPS checks.
var temporaryDNSRow = regexp.MustCompile(`^[0-9.]+ (youtube\.com www\.youtube\.com # zapret-youtube|tr\.rbxcdn\.com # zapret-roblox)-temp-[0-9]+$`)

// Only remove exact single-name rows written by this feature. Manual aliases
// and temporary entries owned by other tools take precedence.
func dnsHostsText(old string, ips map[string]string, clear bool) (string, string) {
	manual := map[string]bool{}
	removed, added := 0, 0
	var out, report strings.Builder
	for line := range strings.SplitAfterSeq(old, "\n") {
		fields, _, _ := strings.Cut(line, "#")
		parts := strings.Fields(fields)
		if !clear && temporaryDNSRow.MatchString(strings.TrimSuffix(line, "\n")) && publicIPv4(parts[0]) && !slices.ContainsFunc(parts[1:], func(name string) bool { return !publicIPv4(ips[name]) }) {
			fmt.Fprintln(&report, strings.Join(parts[1:], ", "), tr("replaced temporary entry"))
			removed++
			continue
		}
		if len(parts) == 2 && slices.Contains(dnsTargets, parts[1]) && publicIPv4(parts[0]) && strings.TrimSuffix(line, "\n") == parts[0]+" "+parts[1]+dnsTag {
			removed++
			continue
		}
		if len(parts) > 1 {
			for _, name := range parts[1:] {
				manual[strings.TrimSuffix(strings.ToLower(name), ".")] = true
			}
		}
		out.WriteString(line)
	}
	if !clear {
		for _, host := range dnsTargets {
			ip := ips[host]
			if !publicIPv4(ip) {
				continue
			}
			if manual[host] {
				fmt.Fprintln(&report, host, tr("already in hosts; skipped"))
				continue
			}
			if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
				out.WriteByte('\n')
			}
			fmt.Fprintln(&out, ip, host+dnsTag)
			added++
		}
	}
	if out.String() != old {
		fmt.Fprintf(&report, tr("/etc/hosts · previous rows: %d · new rows: %d\n"), removed, added)
	} else {
		fmt.Fprintln(&report, tr("No changes to /etc/hosts"))
	}
	return out.String(), report.String()
}

func editDNSHosts(path string, ips map[string]string, clear bool) (string, error) {
	if !clear && len(ips) == 0 {
		return "", errors.New(tr("No verified addresses; hosts unchanged"))
	}
	for host, ip := range ips {
		if !slices.Contains(dnsTargets, host) || !publicIPv4(ip) {
			return "", errors.New(tr("Invalid hosts entry"))
		}
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return "", err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	stat := st.Sys().(*syscall.Stat_t)
	if !st.Mode().IsRegular() || stat.Nlink != 1 || stat.Uid != uint32(os.Geteuid()) {
		return "", errors.New(tr("Unexpected hosts file type or owner"))
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	next, report := dnsHostsText(string(old), ips, clear)
	if next == string(old) {
		return report, nil
	}
	file, err := os.CreateTemp(dir.Name(), ".zapret-go-hosts-*")
	if err != nil {
		return report, err
	}
	defer os.Remove(file.Name())
	if _, err = file.WriteString(next); err == nil {
		err = file.Chown(-1, int(stat.Gid))
	}
	if err == nil {
		err = file.Chmod(st.Mode().Perm())
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return report, err
	}
	if closeErr != nil {
		return report, closeErr
	}
	current, err := os.Lstat(path)
	if err != nil {
		return report, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return report, err
	}
	if !os.SameFile(st, current) || !bytes.Equal(old, data) {
		return report, errors.New(tr("hosts changed; retry"))
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return report, err
	}
	return report + tr("Updated /etc/hosts"), dir.Sync()
}
