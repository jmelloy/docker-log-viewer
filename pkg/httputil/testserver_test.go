package httputil

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"docker-log-parser/pkg/utils"
)

// newReachableServer starts a test server that MakeHTTPRequest can reach. Inside
// Docker, localhost URLs are rewritten to host.docker.internal, so bind to a
// non-loopback interface address instead.
func newReachableServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	if utils.IsRunningInDocker() {
		if ip := nonLoopbackIPv4(); ip != "" {
			listener, err := net.Listen("tcp", ip+":0")
			if err == nil {
				server.Listener.Close()
				server.Listener = listener
			}
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func nonLoopbackIPv4() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() && !ipNet.IP.IsLinkLocalUnicast() && ipNet.IP.To4() != nil {
			return ipNet.IP.String()
		}
	}
	return ""
}
