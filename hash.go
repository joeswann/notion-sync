package main

import (
	"crypto/md5"
	"fmt"
	"os"
	"syscall"
)

func ContentHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return ContentHashBytes(data), nil
}

func ContentHashBytes(data []byte) string {
	return fmt.Sprintf("%x", md5.Sum(data))
}

func FileInode(path string) (uint64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("cannot get inode for %s: unsupported platform", path)
	}
	return stat.Ino, nil
}
