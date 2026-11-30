package cmd

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strings"

	"github.com/LiZeC123/gmh/util"
	"github.com/urfave/cli/v3"
)

// CodecCommand 返回一个通用的格式转换命令：
//
//	raw  <-> base64 (b64) <-> hex
//
// 输入格式由 --from/-f 指定，输出格式由 --to/-t 指定。
// 默认在输出末尾追加换行，方便交互式阅读；-b/--binary 则输出精确字节、不追加换行。
func CodecCommand() *cli.Command {
	return &cli.Command{
		Name:  "codec",
		Usage: "Convert data between raw, base64 (b64), and hex formats",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "from",
				Aliases: []string{"f"},
				Value:   "raw",
				Usage:   "Input format: raw, base64|b64, hex",
			},
			&cli.StringFlag{
				Name:    "to",
				Aliases: []string{"t"},
				Value:   "base64",
				Usage:   "Output format: raw, base64|b64, hex",
			},
			&cli.BoolFlag{
				Name:    "binary",
				Aliases: []string{"b"},
				Usage:   "Emit exact bytes without a trailing newline (for pipes/redirection)",
			},
		},
		Arguments: []cli.Argument{
			&cli.StringArgs{
				Name:      "data",
				Min:       0,
				Max:       1,
				UsageText: "Data to convert. If omitted, reads from standard input",
			},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			inputs, err := util.GetArgsOrStdinInput(c, "data")
			if err != nil {
				return err
			}
			switch len(inputs) {
			case 0:
				return fmt.Errorf("no input provided")
			case 1:
				// ok
			default:
				return fmt.Errorf("expected exactly one input, got %d", len(inputs))
			}

			fromRaw := c.String("from")
			from := normalizeFormat(fromRaw)
			if from == "" {
				return fmt.Errorf("unknown input format %q (want raw, base64|b64, hex)", fromRaw)
			}

			toRaw := c.String("to")
			to := normalizeFormat(toRaw)
			if to == "" {
				return fmt.Errorf("unknown output format %q (want raw, base64|b64, hex)", toRaw)
			}

			raw, err := parseInput(inputs[0], from)
			if err != nil {
				return fmt.Errorf("parse input as %s: %w", from, err)
			}

			out, err := encodeOutput(raw, to)
			if err != nil {
				return err
			}

			// 先写内容，再按需追加换行。两次 Write 避免对 out 底层数组做 append 引发别名问题。
			if _, err := os.Stdout.Write(out); err != nil {
				return err
			}
			if !c.Bool("binary") {
				if _, err := os.Stdout.Write([]byte{'\n'}); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// normalizeFormat 把用户输入统一成内部规范名，支持大小写与简写。
// 返回空串表示无法识别。
func normalizeFormat(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "raw":
		return "raw"
	case "hex":
		return "hex"
	case "b64", "base64":
		return "base64"
	default:
		return ""
	}
}

// parseInput 把字符串按指定格式解码为字节，作为整个转换流程的中间表示。
func parseInput(s, from string) ([]byte, error) {
	switch from {
	case "raw":
		return []byte(s), nil
	case "base64":
		return base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	case "hex":
		return hex.DecodeString(cleanHex(s))
	default:
		return nil, fmt.Errorf("unknown format: %q", from)
	}
}

// encodeOutput 把字节按指定格式编码为字符串字节，不追加换行。
func encodeOutput(b []byte, to string) ([]byte, error) {
	switch to {
	case "raw":
		return b, nil
	case "base64":
		return []byte(base64.StdEncoding.EncodeToString(b)), nil
	case "hex":
		return []byte(hex.EncodeToString(b)), nil
	default:
		return nil, fmt.Errorf("unknown format: %q", to)
	}
}

// cleanHex 去掉 hex 字符串中的空白字符，便于粘贴多行 hex dump。
// 第一期不做 0x 前缀、冒号分隔符等容错，保持行为可预测。
func cleanHex(s string) string {
	return strings.NewReplacer(" ", "", "\n", "", "\r", "", "\t", "").Replace(s)
}
