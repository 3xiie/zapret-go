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
	eol := "\n"
	if strings.Contains(old, "\r\n") || (!strings.Contains(old, "\n") && defaultHostsEOL == "\r\n") {
		eol = "\r\n"
	}
	body, bom := strings.CutPrefix(old, "\ufeff")
	for line := range strings.SplitAfterSeq(body, "\n") {
		row := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		fields, _, _ := strings.Cut(line, "#")
		parts := strings.Fields(fields)
		if !clear && temporaryDNSRow.MatchString(row) && publicIPv4(parts[0]) && !slices.ContainsFunc(parts[1:], func(name string) bool { return !publicIPv4(ips[name]) }) {
			fmt.Fprintln(&report, strings.Join(parts[1:], ", "), tr("replaced temporary entry"))
			removed++
			continue
		}
		if len(parts) == 2 && slices.Contains(dnsTargets, parts[1]) && publicIPv4(parts[0]) && row == parts[0]+" "+parts[1]+dnsTag {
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
				out.WriteString(eol)
			}
			fmt.Fprint(&out, ip, " ", host, dnsTag, eol)
			added++
		}
	}
	if out.String() != body {
		fmt.Fprintf(&report, tr("%s · previous rows: %d · new rows: %d\n"), hostsLabel, removed, added)
	} else {
		fmt.Fprintf(&report, tr("No changes to %s\n"), hostsLabel)
	}
	if bom {
		return "\ufeff" + out.String(), report.String()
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
	lock, err := lockHosts(path)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	st, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || !safeHostsFile(st, lock) {
		return "", errors.New(tr("Unexpected hosts file type or owner"))
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(old, 0) >= 0 {
		return "", errors.New(tr("Invalid hosts entry"))
	}
	next, report := dnsHostsText(string(old), ips, clear)
	if next == string(old) {
		return report, nil
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".zapret-go-hosts-*")
	if err != nil {
		return report, err
	}
	defer os.Remove(file.Name())
	if _, err = file.WriteString(next); err == nil {
		err = prepareHostsFile(file, st)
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
	if err = replaceHosts(file.Name(), path, lock); err != nil {
		return report, err
	}
	return report + fmt.Sprintf(tr("Updated %s"), hostsLabel), nil
}
