package main

import (
	"os"
	"path/filepath"
	"syscall"
)

const hostsLabel = "/etc/hosts"
const defaultHostsEOL = "\n"
const saveHostsHelp = "S save to /etc/hosts (sudo) · Esc back"

func systemHostsPath() string { return hostsLabel }

func lockHosts(path string) (*os.File, error) {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}

func safeHostsFile(st os.FileInfo, _ *os.File) bool {
	stat := st.Sys().(*syscall.Stat_t)
	return stat.Nlink == 1 && stat.Uid == uint32(os.Geteuid())
}

func prepareHostsFile(file *os.File, st os.FileInfo) error {
	if err := file.Chown(-1, int(st.Sys().(*syscall.Stat_t).Gid)); err != nil {
		return err
	}
	return file.Chmod(st.Mode().Perm())
}

func replaceHosts(tmp, path string, dir *os.File) error {
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return dir.Sync()
}
