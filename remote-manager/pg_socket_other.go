//go:build !linux

package main

import "syscall"

func pgSocketOptions(string, string, syscall.RawConn) error { return nil }
