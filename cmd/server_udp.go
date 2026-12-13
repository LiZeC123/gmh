package cmd

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	"github.com/LiZeC123/gmh/util"
	"github.com/urfave/cli/v3"
)

const (
	// UDP 数据报最大为 65535 字节，留出缓冲避免截断
	udpReadBufferSize = 65535
	// 内核收发缓冲区留足余量，保证接近上限的报文也能正常收发
	udpSocketBufferSize = 1 << 20
	// 控制台预览的最大字节数
	udpPreviewBytes = 256
)

func UDPServerCommand() *cli.Command {
	return &cli.Command{
		Name:  "udp",
		Usage: "Start a UDP echo server",
		Description: "Echo every received datagram back to its sender.\n\n" +
			"Example:\n" +
			"  gmh server udp -p 9000",
		Flags: []cli.Flag{
			&cli.Uint16Flag{
				Name:     "port",
				Aliases:  []string{"p"},
				Value:    defaultPort,
				Required: false,
				Usage:    "UDP port to listen on",
			},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			return StartUDPServer(c.Uint16("port"))
		},
	}
}

func StartUDPServer(port uint16) error {
	addr := fmt.Sprintf(":%d", port)
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return err
	}
	defer util.CloseWithLog(conn)

	fmt.Printf("UDP 回显服务器正在监听 %s...\n", conn.LocalAddr())
	return serveUDP(conn)
}

// serveUDP 循环读取数据报，先原样回显，再打印内容。
// 先回显可以避免控制台 I/O 影响客户端测得的 RTT。
func serveUDP(conn net.PacketConn) error {
	tuneUDPSocket(conn)
	buf := make([]byte, udpReadBufferSize)
	for {
		n, remote, err := conn.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			log.Printf("读取 UDP 数据报错误: %v", err)
			continue
		}

		data := append([]byte(nil), buf[:n]...)
		if _, err := conn.WriteTo(data, remote); err != nil {
			log.Printf("回显 UDP 数据报错误: %v", err)
		}
		printUDPDatagram(remote, data)
	}
}

// tuneUDPSocket 扩大收发缓冲区，避免大报文（MTU/分片测试）被内核拒绝或丢弃。
func tuneUDPSocket(conn net.PacketConn) {
	udpConn, ok := conn.(*net.UDPConn)
	if !ok {
		return
	}
	if err := udpConn.SetReadBuffer(udpSocketBufferSize); err != nil {
		log.Printf("设置 UDP 接收缓冲区失败: %v", err)
	}
	if err := udpConn.SetWriteBuffer(udpSocketBufferSize); err != nil {
		log.Printf("设置 UDP 发送缓冲区失败: %v", err)
	}
}

func printUDPDatagram(remote net.Addr, data []byte) {
	fmt.Println("===== 接收到的 UDP 数据报 =====")
	fmt.Printf("来源: %v\n", remote)
	fmt.Printf("长度: %d 字节\n", len(data))
	if len(data) > udpPreviewBytes {
		fmt.Printf("内容: %q ... (truncated, total %d bytes)\n", data[:udpPreviewBytes], len(data))
	} else {
		fmt.Printf("内容: %q\n", data)
	}
	fmt.Println("============================")
}
