package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Split before substituting paths. Quotes group text; backslashes in Windows paths are literal.
func profileWords(text string) ([]string, error) {
	var words []string
	var word strings.Builder
	var quote rune
	for _, r := range strings.TrimPrefix(text, "\ufeff") {
		switch {
		case r == 0:
			return nil, errors.New(tr("NUL in argument"))
		case r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
		case strings.ContainsRune(" \t\r\n", r):
			if word.Len() > 0 {
				words = append(words, word.String())
				word.Reset()
			}
		default:
			word.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, errors.New(tr("Unclosed quote in arguments"))
	}
	if word.Len() > 0 {
		words = append(words, word.String())
	}
	return words, nil
}

func windowsSettings(config []byte) (map[string]string, error) {
	c := map[string]string{
		"STRATEGY":              "general",
		"GAME_FILTER_MODE":      "disabled",
		"GAME_FILTER_TCP_RANGE": "1024-65535",
		"GAME_FILTER_UDP_RANGE": "1024-65535",
		"IPSET_MODE":            "loaded",
		"YOUTUBE_WS_MODE":       "disabled",
	}
	for line := range strings.SplitSeq(strings.TrimPrefix(string(config), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf(tr("Invalid config.env line: %s"), line)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if strings.HasPrefix(v, `"`) {
			if len(v) < 2 || !strings.HasSuffix(v, `"`) {
				return nil, fmt.Errorf(tr("%s: unclosed quote"), k)
			}
			v = v[1 : len(v)-1]
		}
		if v != "" {
			c[k] = v
		}
	}
	return c, nil
}

var profileToken = regexp.MustCompile(`\$\{|\$[A-Za-z_]|%[A-Za-z_][A-Za-z0-9_]*%`)

func renderWindows(c map[string]string) ([]string, error) {
	name := c["STRATEGY"]
	if name == "" || strings.ContainsAny(name, `/\:`) || !filepath.IsLocal(name+".conf") {
		return nil, fmt.Errorf(tr("Invalid profile: %s"), name)
	}
	data, err := os.ReadFile(filepath.Join("profiles", name+".conf"))
	if err != nil {
		return nil, err
	}
	words, err := profileWords(string(data))
	if err != nil {
		return nil, err
	}
	if len(words) == 0 {
		return nil, fmt.Errorf(tr("Empty profile: %s"), name)
	}
	extra, err := profileWords(c["EXTRA_ARGS"])
	if err != nil {
		return nil, err
	}
	tcp, udp := c["GAME_FILTER_TCP_RANGE"], c["GAME_FILTER_UDP_RANGE"]
	for _, ports := range []string{tcp, udp} {
		lo, hi, pair := strings.Cut(ports, "-")
		if !pair {
			hi = lo
		}
		a, e1 := strconv.ParseUint(lo, 10, 16)
		b, e2 := strconv.ParseUint(hi, 10, 16)
		if e1 != nil || e2 != nil || a == 0 || a > b {
			return nil, fmt.Errorf(tr("Invalid port range: %s"), ports)
		}
	}
	switch c["GAME_FILTER_MODE"] {
	case "disabled":
		tcp, udp = "12", "12"
	case "tcp":
		udp = "12"
	case "udp":
		tcp = "12"
	case "all":
	default:
		return nil, fmt.Errorf("GAME_FILTER_MODE: %s", c["GAME_FILTER_MODE"])
	}
	args := []string{"--wf-tcp-out=80,443,2053,2083,2087,2096,8443," + tcp, "--wf-udp-out=443,19294-19344,50000-50100," + udp}
	var options, ws []string
	if mode := c["YOUTUBE_WS_MODE"]; mode != "disabled" {
		options = []string{"--wf-tcp-empty=1", "--ipcache-hostname=1", "--lua-init=@" + filepath.FromSlash("../lua/wssize-retry.lua")}
		ws = strings.Fields("--name=GooglevideoWS --filter-tcp=443 --hostlist-domains=googlevideo.com --payload=all --lua-desync=wssize_first_retry --lua-desync=wssize_fixer:wsize=1:scale=1 --payload=tls_client_hello")
		var pos string
		switch mode {
		case "ws-fake":
			options = append(options, "--blob=gz:0x00000000")
			ws = append(ws, "--lua-desync=fake:blob=gz:tcp_seq=-10000:tcp_ack=-66000:ip_id=zero:repeats=5")
			pos = "1,midsld"
		case "ws-disorder":
			pos = "1,midsld-1"
		case "ws-disorder2":
			pos = "1,sld+2,midsld+2,endhost-3"
		default:
			return nil, fmt.Errorf("YOUTUBE_WS_MODE: %s", mode)
		}
		ws = append(ws, "--lua-desync=multidisorder:pos="+pos+":ip_id=zero", "--new")
	}
	ipset := "../lists/ipset-all.txt"
	switch mode := c["IPSET_MODE"]; mode {
	case "loaded":
	case "any", "none":
		ipset = "../.state/ipset." + mode + ".txt"
	default:
		return nil, fmt.Errorf("IPSET_MODE: %s", mode)
	}
	// winws2 runs in bin; relative paths also avoid repeating a long install path.
	replace := strings.NewReplacer(
		"${LISTS}/ipset-all.txt", filepath.FromSlash(ipset),
		"${LISTS}/", filepath.FromSlash("../lists/"),
		"${LUA}/", filepath.FromSlash("../lua/"),
		"${BIN}", ".", "${ROOT}", "..",
		"${GAME_FILTER_TCP}", tcp, "${GAME_FILTER_UDP}", udp,
	)
	for i, word := range append(words, extra...) {
		switch word {
		case "${YOUTUBE_WS_OPTIONS}":
			args = append(args, options...)
		case "${YOUTUBE_WS_PROFILE}":
			args = append(args, ws...)
		default:
			arg := replace.Replace(word)
			if (i < len(words) && !strings.HasPrefix(arg, "--")) || profileToken.MatchString(arg) || strings.ContainsAny(arg, "\r\n") {
				return nil, fmt.Errorf(tr("Invalid argument: %s"), arg)
			}
			args = append(args, arg)
		}
	}
	return args, nil
}

func windowsArgs(config []byte) ([]string, error) {
	c, err := windowsSettings(config)
	if err != nil {
		return nil, err
	}
	args, err := renderWindows(c)
	if err != nil {
		return nil, err
	}
	if mode := c["IPSET_MODE"]; mode != "loaded" {
		if err := os.MkdirAll(".state", 0700); err != nil {
			return nil, err
		}
		var data []byte
		if mode == "none" {
			data = []byte("203.0.113.113/32\n")
		}
		if err := os.WriteFile(filepath.Join(".state", "ipset."+mode+".txt"), data, 0600); err != nil {
			return nil, err
		}
	}
	return args, nil
}

func windowsCheck() error {
	config, err := os.ReadFile("config.env")
	if os.IsNotExist(err) {
		config, err = os.ReadFile("config.default.env")
	}
	if err != nil {
		return err
	}
	c, err := windowsSettings(config)
	if err != nil {
		return err
	}
	if _, err := renderWindows(c); err != nil {
		return err
	}
	files, err := filepath.Glob("profiles/*.conf")
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New(tr("No profiles in profiles/"))
	}
	// Exercise optional dependencies even when disabled, without preparing runtime IP sets.
	c["IPSET_MODE"], c["YOUTUBE_WS_MODE"] = "loaded", "ws-fake"
	for _, file := range files {
		c["STRATEGY"] = strings.TrimSuffix(filepath.Base(file), ".conf")
		args, err := renderWindows(c)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		for _, arg := range args {
			key, path, _ := strings.Cut(arg, "=")
			switch key {
			case "--lua-init":
				if !strings.HasPrefix(path, "@") {
					continue
				}
				path = path[1:]
			case "--ipset", "--ipset-exclude", "--hostlist", "--hostlist-exclude":
			default:
				continue
			}
			if !filepath.IsAbs(path) {
				path = filepath.Join("bin", path)
			}
			info, err := os.Stat(path)
			if err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf(tr("%s: expected a regular file at %s"), file, path)
			}
		}
	}
	return nil
}
