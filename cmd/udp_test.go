package cmd

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"time"
)

// startTestUDPServer 在随机端口启动一个 UDP Echo 服务，返回地址和关闭函数。
func startTestUDPServer(t *testing.T) (string, func()) {
	t.Helper()

	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- serveUDP(conn)
	}()

	return conn.LocalAddr().String(), func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close udp listener: %v", err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serveUDP returned error: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("serveUDP did not stop after listener closed")
		}
	}
}

func TestServeUDPEcho(t *testing.T) {
	addr, stop := startTestUDPServer(t)
	defer stop()

	remote, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		t.Fatalf("resolve %s: %v", addr, err)
	}
	client, err := net.DialUDP("udp", nil, remote)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer func() {
		if err := client.Close(); err != nil {
			t.Errorf("close client: %v", err)
		}
	}()

	payloads := [][]byte{
		[]byte("hello"),
		{0x00, 0x01, 0xfe, 0xff},
		bytes.Repeat([]byte("0123456789"), 140),
	}
	for i, payload := range payloads {
		if err := client.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatalf("case %d set deadline: %v", i, err)
		}
		if _, err := client.Write(payload); err != nil {
			t.Fatalf("case %d write: %v", i, err)
		}

		buf := make([]byte, udpReadBufferSize)
		n, err := client.Read(buf)
		if err != nil {
			t.Fatalf("case %d read: %v", i, err)
		}
		if !bytes.Equal(buf[:n], payload) {
			t.Fatalf("case %d: echoed %d bytes, want %d bytes", i, n, len(payload))
		}
	}
}

func TestDoUDPingProbe(t *testing.T) {
	addr, stop := startTestUDPServer(t)
	defer stop()

	for _, size := range []int{1, defaultUDPingSize, 1024, maxUDPingPayloadSize} {
		payload := makeUDPingPayload(size)
		rtt, err := doUDPingProbe(addr, payload, 2*time.Second)
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		if rtt <= 0 {
			t.Errorf("size %d: rtt = %v, want > 0", size, rtt)
		}
	}
}

func TestDoUDPingProbeMismatch(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close listener: %v", err)
		}
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, udpReadBufferSize)
		_, remote, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		_, _ = conn.WriteTo([]byte("wrong"), remote)
	}()

	_, err = doUDPingProbe(conn.LocalAddr().String(), []byte("hello"), 2*time.Second)
	if !errors.Is(err, errUDPEchoMismatch) {
		t.Fatalf("probe error = %v, want echo mismatch", err)
	}
	<-done
}

func TestDoUDPingProbeTimeout(t *testing.T) {
	// 只绑定端口、不回显，模拟丢包。
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close listener: %v", err)
		}
	}()

	start := time.Now()
	_, err = doUDPingProbe(conn.LocalAddr().String(), []byte("hello"), 100*time.Millisecond)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("probe succeeded, want timeout")
	}
	if elapsed < 50*time.Millisecond {
		t.Fatalf("probe returned after %v, want about 100ms", elapsed)
	}
}

func TestMakeUDPingPayload(t *testing.T) {
	const size = 30
	payload := makeUDPingPayload(size)
	if len(payload) != size {
		t.Fatalf("payload length = %d, want %d", len(payload), size)
	}
	for i, b := range payload {
		want := byte('a' + i%26)
		if b != want {
			t.Fatalf("payload[%d] = %q, want %q", i, b, want)
		}
	}
}

func TestValidateUDPingOptions(t *testing.T) {
	tests := []struct {
		name    string
		port    uint16
		timeout uint8
		count   uint8
		size    uint16
		wantErr bool
	}{
		{name: "valid", port: 8080, timeout: 2, count: 4, size: 16},
		{name: "zero port", port: 0, timeout: 2, count: 4, size: 16, wantErr: true},
		{name: "zero timeout", port: 8080, timeout: 0, count: 4, size: 16, wantErr: true},
		{name: "zero count", port: 8080, timeout: 2, count: 0, size: 16, wantErr: true},
		{name: "zero size", port: 8080, timeout: 2, count: 4, size: 0, wantErr: true},
		{name: "too large size", port: 8080, timeout: 2, count: 4, size: 65508, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateUDPingOptions(tt.port, tt.timeout, tt.count, tt.size)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateUDPingOptions() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
