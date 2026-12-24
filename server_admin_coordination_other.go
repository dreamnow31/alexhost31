//go:build !linux

package main

import (
	"errors"
	"net"
)

func lockServerManagementFile(path string) (func(), error) {
	return nil, errors.New("managed server operations require Linux flock")
}

func authorizedAdminSocketPeer(net.Conn) bool {
	return false
}


func prepareAdminSocketPath(string) error {
	return errors.New("managed admin socket requires Linux")
}
