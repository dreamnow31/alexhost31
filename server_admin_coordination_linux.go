package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func lockServerManagementFile(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if os.IsExist(err) {
		file, err = os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	}
	if err != nil {
		return nil, err
	}
	fail := func() (func(), error) { file.Close(); return nil, fmt.Errorf("unsafe or busy management lock") }
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 {
		return fail()
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		return fail()
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fail()
	}
	return func() { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN); _ = file.Close() }, nil
}

func authorizedAdminSocketPeer(conn net.Conn) bool {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return false
	}
	var credentials *syscall.Ucred
	var socketErr error
	if err := raw.Control(func(fd uintptr) {
		credentials, socketErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || socketErr != nil || credentials == nil {
		return false
	}
	return credentials.Uid == uint32(os.Geteuid())
}


// prepareAdminSocketPath creates a private parent directory and removes only
// an existing socket owned by this daemon identity. It never follows or
// removes a regular file or symlink at the socket path.
func prepareAdminSocketPath(path string) error {
	if strings.TrimSpace(path) == "" || filepath.Clean(path) != path {
		return fmt.Errorf("invalid admin socket path")
	}
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	parentInfo, err := os.Lstat(parent)
	if err != nil {
		return err
	}
	if !parentInfo.IsDir() || parentInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("admin socket parent is not a real directory")
	}
	parentStat, ok := parentInfo.Sys().(*syscall.Stat_t)
	if !ok || parentStat.Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("admin socket parent has unexpected owner")
	}
	if err := os.Chmod(parent, 0700); err != nil {
		return err
	}
	entry, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if entry.Mode()&os.ModeSymlink != 0 || entry.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("refusing to replace non-socket admin path")
	}
	entryStat, ok := entry.Sys().(*syscall.Stat_t)
	if !ok || entryStat.Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("existing admin socket has unexpected owner")
	}
	conn, dialErr := net.DialTimeout("unix", path, 150*time.Millisecond)
	if dialErr == nil {
		_ = conn.Close()
		return fmt.Errorf("admin socket is already accepting connections")
	}
	if !errors.Is(dialErr, syscall.ECONNREFUSED) {
		return fmt.Errorf("cannot safely determine whether admin socket is stale: %w", dialErr)
	}
	return os.Remove(path)
}
