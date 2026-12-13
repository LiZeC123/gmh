package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/LiZeC123/gmh/util"
	"github.com/urfave/cli/v3"
)

const (
	// 默认端口与 `gmh server udp` 保持一致，方便本机自测
	defaultUDPingPort  = defaultPort
	defaultUDPingCount = 10
	defaultUDPingSize  = 32
	// UDP 载荷上限（IPv4 的 65507；同时兼容 IPv6）
	maxUDPingPayloadSize = 65507
)

var errUDPEchoMismatch = errors.New("echo mismatch")

func UDPingCommand() *cli.Command {
	return &cli.Command{
		Name:  "udping",
		Usage: "Measure UDP echo latency",
		Description: "Send a payload to a UDP echo server and wait for the same bytes back.\n" +
			"Payloads start with `gmh udping <probe>/<count>` when --size allows;\n" +
			"the rest is filled with a fixed pattern.\n" +
			"Use it with `gmh server udp`.\n\n" +
			"Example:\n" +
			"  gmh udping 127.0.0.1 -p 8080\n" +
			"  gmh udping example.com -p 9000 -c 20 -s 64",
		Arguments: []cli.Argument{
			&cli.StringArgs{
				Name: "host",
				Min:  1,
				Max:  -1,
			},
		},
		Flags: []cli.Flag{
			&cli.Uint16Flag{
				Name:     "port",
				Aliases:  []string{"p"},
				Value:    defaultUDPingPort,
				Required: false,
				Usage:    "UDP port to probe",
			},
			&cli.Uint8Flag{
				Name:     "timeout",
				Aliases:  []string{"t"},
				Value:    defaultTimeout,
				Required: false,
				Usage:    "Timeout per probe in seconds",
			},
			&cli.Uint8Flag{
				Name:     "count",
				Aliases:  []string{"c"},
				Value:    defaultUDPingCount,
				Required: false,
				Usage:    "Number of probes per host",
			},
			&cli.Uint16Flag{
				Name:     "size",
				Aliases:  []string{"s"},
				Value:    defaultUDPingSize,
				Required: false,
				Usage:    "Payload size in bytes (1-65507)",
			},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			hosts := c.StringArgs("host")
			port := c.Uint16("port")
			timeout := c.Uint8("timeout")
			count := c.Uint8("count")
			size := c.Uint16("size")

			if err := validateUDPingOptions(port, timeout, count, size); err != nil {
				return err
			}

			for _, host := range hosts {
				if err := UDPing(host, port, timeout, count, size); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func validateUDPingOptions(port uint16, timeout, count uint8, size uint16) error {
	if port == 0 {
		return errors.New("port must be between 1 and 65535")
	}
	if timeout == 0 {
		return errors.New("timeout must be at least 1 second")
	}
	if count == 0 {
		return errors.New("count must be at least 1")
	}
	if size == 0 || int(size) > maxUDPingPayloadSize {
		return fmt.Errorf("size must be between 1 and %d bytes", maxUDPingPayloadSize)
	}
	return nil
}

// UDPing 对单个主机执行 count 次 UDP 回显探测，并打印 tcping 风格的统计。
func UDPing(host string, port uint16, timeout, count uint8, size uint16) error {
	if err := validateUDPingOptions(port, timeout, count, size); err != nil {
		return err
	}

	target := net.JoinHostPort(host, strconv.Itoa(int(port)))
	probeTimeout := time.Duration(timeout) * time.Second

	var rtts []time.Duration
	success, fail := 0, 0

	for probe := 1; probe <= int(count); probe++ {
		payload := makeUDPingPayload(int(size), probe, int(count))
		rtt, err := doUDPingProbe(target, payload, probeTimeout)
		if err != nil {
			status := "No response"
			if errors.Is(err, errUDPEchoMismatch) {
				status = "Unexpected reply"
			}
			fmt.Printf("Probing %v - %s - time=%v (err=%v)\n", target, status, rtt, err)
			fail++
			continue
		}

		fmt.Printf("Probing %v - Reply received - time=%v\n", target, rtt)
		success++
		rtts = append(rtts, rtt)
	}

	total := success + fail
	fmt.Printf("Ping statistics for %v\n", target)
	fmt.Printf("\t %v probes sent.\n", total)
	fmt.Printf("\t %v successful, %v failed.  (%v%% fail)\n", success, fail, float32(fail*100)/float32(total))
	if len(rtts) > 0 {
		minRTT, maxRTT, avgRTT := stats(rtts)
		fmt.Printf("\t RTT min/avg/max = %v/%v/%v\n", minRTT, avgRTT, maxRTT)
	}
	fmt.Println()

	return nil
}

// doUDPingProbe 发送一次载荷并等待完全相同的回显，返回纯 RTT。
// DNS 解析与 socket 创建不计入返回值，仅受 timeout 约束。
func doUDPingProbe(target string, payload []byte, timeout time.Duration) (time.Duration, error) {
	dialStart := time.Now()
	conn, err := net.DialTimeout("udp", target, timeout)
	if err != nil {
		return time.Since(dialStart), err
	}
	defer util.CloseWithLog(conn)

	// 扩大缓冲区，支持接近 UDP 上限的载荷。
	if udpConn, ok := conn.(*net.UDPConn); ok {
		_ = udpConn.SetReadBuffer(udpSocketBufferSize)
		_ = udpConn.SetWriteBuffer(udpSocketBufferSize)
	}

	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return 0, err
	}

	buf := make([]byte, udpReadBufferSize)
	start := time.Now()
	if _, err := conn.Write(payload); err != nil {
		return time.Since(start), err
	}

	n, err := conn.Read(buf)
	rtt := time.Since(start)
	if err != nil {
		return rtt, err
	}
	if n != len(payload) || !bytes.Equal(buf[:n], payload) {
		return rtt, fmt.Errorf("%w: sent %d bytes, received %d", errUDPEchoMismatch, len(payload), n)
	}

	return rtt, nil
}

// makeUDPingPayload 生成确定性的测试载荷。
// 空间足够时以 "gmh udping <probe>/<count>" 开头，剩余空间用固定字符填充；
// 空间不足时整个载荷使用固定字符填充，便于识别和校验。
func makeUDPingPayload(size, probe, count int) []byte {
	payload := make([]byte, size)
	header := fmt.Sprintf("gmh udping %d/%d", probe, count)

	offset := 0
	if len(header) <= size {
		copy(payload, header)
		offset = len(header)
	}
	for i := offset; i < size; i++ {
		payload[i] = byte('a' + (i-offset)%26)
	}

	return payload
}
