//go:build !linux

package main

func dropNewPrivileges() error { return nil }
