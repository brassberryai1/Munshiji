package main

import (
	"net"
	"sync"
	"time"
)

const appPortBase = 8090

var APPPORT = 0

var (
	phoneMu       sync.Mutex
	PHONE_FETCHES int
	PHONE_LAST    time.Time
)

// lanIP: is PC ka WiFi wala pata, jo phone ko batana hai.
func lanIP() string {
	ifs, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var fallback string
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			// Private ranges pehle (192.168, 10., 172.16-31).
			if ip4[0] == 192 && ip4[1] == 168 {
				return ip4.String()
			}
			if ip4[0] == 10 {
				if fallback == "" {
					fallback = ip4.String()
				}
			}
			if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 && fallback == "" {
				fallback = ip4.String()
			}
			if fallback == "" {
				fallback = ip4.String()
			}
		}
	}
	return fallback
}
