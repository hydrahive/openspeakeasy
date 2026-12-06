package httpapi

import (
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReadDeadlineByRequestType(t *testing.T) {
	for _, c := range []struct {
		method, path string
		want         time.Duration
	}{
		{"POST", "/api/v1/login", readTimeoutAPI},
		{"POST", "/api/v1/register", readTimeoutAPI},
		{"PUT", "/api/v1/rooms/!x:a.example.org/read", readTimeoutAPI},
		{"DELETE", "/api/v1/invites/1", readTimeoutAPI},
		{"POST", "/api/v1/rooms/!x:a.example.org/attachments", readTimeoutUpload},
		{"POST", "/api/v1/rooms/!x:a.example.org/events", readTimeoutAPI},
		{"GET", "/api/v1/ws", 0},
		{"GET", "/api/v1/rooms", 0},
		{"GET", "/", 0},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		if got := readDeadline(r); got != c.want {
			t.Errorf("%s %s: Frist %v statt %v", c.method, c.path, got, c.want)
		}
	}
}

// Mit echtem Netz und dem echten Handler: Eine Anmeldung, deren Rumpf nur tröpfelt, wird nach der Frist beendet; ein
// Upload bekommt dagegen die längere Frist, und die Echtzeit-Verbindung keine. Die Fristen sind hier verkürzt, damit der
// Test schnell bleibt; die Verdrahtung (secureHeaders setzt sie vor dem Handler) ist dieselbe wie im Betrieb.
func TestSlowBodyIsCutOff(t *testing.T) {
	alt1, alt2 := readTimeoutAPI, readTimeoutUpload
	readTimeoutAPI, readTimeoutUpload = 700*time.Millisecond, 4*time.Second
	t.Cleanup(func() { readTimeoutAPI, readTimeoutUpload = alt1, alt2 })
	e := newEnv(t)
	srv := httptest.NewServer(e.h)
	defer srv.Close()

	// dauer: Wie lange hält der Server eine Anfrage mit tröpfelndem Rumpf offen (höchstens bis grenze)?
	dauer := func(kopf string, grenze time.Duration) (time.Duration, bool) {
		c, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, _ = c.Write([]byte(kopf + "Host: a.example.org\r\nOrigin: " + base + "\r\nContent-Type: application/json\r\nContent-Length: 100000\r\n\r\n{"))
		start := time.Now()
		done := make(chan struct{})
		go func() { _, _ = io.Copy(io.Discard, c); close(done) }()
		tick := time.NewTicker(150 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return time.Since(start), true
			case <-tick.C:
				if time.Since(start) > grenze {
					return time.Since(start), false
				}
				_, _ = c.Write([]byte(" "))
			}
		}
	}
	if d, beendet := dauer("POST /api/v1/login HTTP/1.1\r\n", 5*time.Second); !beendet || d > 2*time.Second {
		t.Errorf("Anmeldung mit tröpfelndem Rumpf: beendet=%v nach %v (erwartet nach etwa 0,7 s)", beendet, d)
	}
	// Ein Upload braucht länger, wird aber ebenfalls beendet (nach 4 s, nicht nach 0,7 s).
	owner := e.account("owner", "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	d, beendet := dauer("POST /api/v1/rooms/"+room+"/attachments?name=a.bin HTTP/1.1\r\nCookie: "+cookieSecure+"="+owner.Value+"\r\n", 8*time.Second)
	if !beendet || d < 3*time.Second || d > 6*time.Second {
		t.Errorf("Upload mit tröpfelndem Rumpf: beendet=%v nach %v (erwartet nach etwa 4 s: längere Frist, aber nicht unbegrenzt)", beendet, d)
	}
}
