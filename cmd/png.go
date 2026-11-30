package cmd

import (
	"slices"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"

	"github.com/urfave/cli/v3"
)

type Header struct {
	Start byte
	PNG   [3]byte
	CRLF  [2]byte
	EOF   byte
	LF    byte
}

type Chunk struct {
	Length int32
	Type   [4]byte
	Data   []byte
	CRC    uint32
}

type PNGFile struct {
	Header
	Chunks []*Chunk
}

var IEND = [4]byte{'I', 'E', 'N', 'D'}
var IMSG = [4]byte{'r', 'M', 'S', 't'}

// 上限防护：PNG 规范要求 chunk length ≤ 2^31-1；
// 这里进一步收敛到 1GiB，避免恶意文件触发 OOM。
const maxChunkLength = 1 << 30

// chunkCRC 按 PNG 规范计算：CRC-32(IEEE)，覆盖 Type + Data。
func chunkCRC(c *Chunk) uint32 {
	h := crc32.NewIEEE()
	_, _ = h.Write(c.Type[:])
	_, _ = h.Write(c.Data)
	return h.Sum32()
}

// ---------- 读 ----------

func LoadPNG(filename string) (*PNGFile, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", filename, err)
	}
	defer file.Close()

	img := &PNGFile{}
	if err := binary.Read(file, binary.BigEndian, &img.Header); err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	if img.Header.Start != 0x89 || img.Header.PNG != [3]byte{'P', 'N', 'G'} {
		return nil, fmt.Errorf("%s: not a PNG file", filename)
	}

	chunkType := [4]byte{}
	for chunkType != IEND {
		chunk, err := ReadChunk(file)
		if err != nil {
			return nil, err
		}
		img.Chunks = append(img.Chunks, chunk)
		chunkType = chunk.Type
	}
	return img, nil
}

func ReadChunk(r io.Reader) (*Chunk, error) {
	chunk := &Chunk{}
	if err := binary.Read(r, binary.BigEndian, &chunk.Length); err != nil {
		return nil, fmt.Errorf("read chunk length: %w", err)
	}
	if chunk.Length < 0 || chunk.Length > maxChunkLength {
		return nil, fmt.Errorf("invalid chunk length %d", chunk.Length)
	}

	if err := binary.Read(r, binary.BigEndian, &chunk.Type); err != nil {
		return nil, fmt.Errorf("read chunk type: %w", err)
	}

	chunk.Data = make([]byte, chunk.Length)
	if _, err := io.ReadFull(r, chunk.Data); err != nil {
		return nil, fmt.Errorf("read chunk data: %w", err)
	}

	if err := binary.Read(r, binary.BigEndian, &chunk.CRC); err != nil {
		return nil, fmt.Errorf("read chunk crc: %w", err)
	}
	return chunk, nil
}

// ---------- 写 ----------

// Save 用临时文件 + rename 实现原子替换，保留原文件权限。
func (img *PNGFile) Save(outFile string) error {
	mode := os.FileMode(0644)
	if info, err := os.Stat(outFile); err == nil {
		mode = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(filepath.Dir(outFile), ".png-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	// rename 成功后此 defer 是 no-op；中途失败时清理临时文件。
	defer func() { _ = os.Remove(tmpName) }()

	if err := binary.Write(tmp, binary.BigEndian, img.Header); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write header: %w", err)
	}

	for _, chunk := range img.Chunks {
		chunk.CRC = chunkCRC(chunk)
		length := int32(len(chunk.Data))
		if err := binary.Write(tmp, binary.BigEndian, length); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("write chunk length: %w", err)
		}
		if err := binary.Write(tmp, binary.BigEndian, chunk.Type); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("write chunk type: %w", err)
		}
		if _, err := tmp.Write(chunk.Data); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("write chunk data: %w", err)
		}
		if err := binary.Write(tmp, binary.BigEndian, chunk.CRC); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("write chunk crc: %w", err)
		}
	}

	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := os.Rename(tmpName, outFile); err != nil {
		return fmt.Errorf("replace %s: %w", outFile, err)
	}
	return nil
}

// RemoveChunks 从内存中过滤掉指定类型的 chunk，语义显式。
func (img *PNGFile) RemoveChunks(types ...[4]byte) {
	if len(types) == 0 {
		return
	}
	kept := img.Chunks[:0]
	for _, chunk := range img.Chunks {
		drop := slices.Contains(types, chunk.Type)
		if !drop {
			kept = append(kept, chunk)
		}
	}
	img.Chunks = kept
}

// ---------- 业务操作 ----------

func (img *PNGFile) Embed() error {
	msg, err := io.ReadAll(os.Stdin)
	if err != nil {
		return fmt.Errorf("read stdin: %w", err)
	}
	if len(msg) == 0 {
		return errors.New("refuse to embed empty data")
	}

	n := len(img.Chunks)
	if n == 0 || img.Chunks[n-1].Type != IEND {
		return errors.New("PNG has no IEND chunk")
	}
	eofChunk := img.Chunks[n-1]
	img.Chunks = img.Chunks[:n-1]

	chunk := &Chunk{Length: int32(len(msg)), Type: IMSG, Data: msg}
	chunk.CRC = chunkCRC(chunk)
	img.Chunks = append(img.Chunks, chunk, eofChunk)
	return nil
}

func (img *PNGFile) Extract() error {
	for _, chunk := range img.Chunks {
		if chunk.Type != IMSG {
			continue
		}
		if _, err := os.Stdout.Write(chunk.Data); err != nil {
			return fmt.Errorf("write stdout: %w", err)
		}
	}
	return nil
}

func (img *PNGFile) Show() error {
	h := img.Header
	if _, err := fmt.Printf("Header: %x %x %x %x %x\n", h.Start, h.PNG, h.CRLF, h.EOF, h.LF); err != nil {
		return err
	}
	for _, chunk := range img.Chunks {
		if _, err := fmt.Printf("Type: %v Length %d\n", string(chunk.Type[:]), chunk.Length); err != nil {
			return err
		}
	}
	return nil
}

// ---------- 顶层包装 ----------

func Embed(pngFile string) error {
	img, err := LoadPNG(pngFile)
	if err != nil {
		return err
	}
	if err := img.Embed(); err != nil {
		return err
	}
	return img.Save(pngFile)
}

func Extract(pngFile string) error {
	img, err := LoadPNG(pngFile)
	if err != nil {
		return err
	}
	return img.Extract()
}

func Show(pngFile string) error {
	img, err := LoadPNG(pngFile)
	if err != nil {
		return err
	}
	return img.Show()
}

func Clear(pngFile string) error {
	img, err := LoadPNG(pngFile)
	if err != nil {
		return err
	}
	img.RemoveChunks(IMSG)
	return img.Save(pngFile)
}

// ---------- CLI ----------

func PngCommand() *cli.Command {
	fileArg := func() cli.Argument {
		return &cli.StringArg{Name: "file", UsageText: "path to the PNG file"}
	}
	run := func(op func(string) error) func(context.Context, *cli.Command) error {
		return func(ctx context.Context, c *cli.Command) error {
			file := c.StringArg("file")
			if file == "" {
				return errors.New("missing PNG file argument")
			}
			return op(file)
		}
	}

	return &cli.Command{
		Name:  "png",
		Usage: "embed/extract custom chunks in PNG files",
		Commands: []*cli.Command{
			{
				Name:      "embed",
				Usage:     "embed data from stdin into the PNG (in place)",
				Arguments: []cli.Argument{fileArg()},
				Action:    run(Embed),
			},
			{
				Name:      "extract",
				Usage:     "extract embedded data from the PNG to stdout",
				Arguments: []cli.Argument{fileArg()},
				Action:    run(Extract),
			},
			{
				Name:      "show",
				Usage:     "print the PNG chunk structure",
				Arguments: []cli.Argument{fileArg()},
				Action:    run(Show),
			},
			{
				Name:      "clear",
				Usage:     "remove all embedded data from the PNG (in place)",
				Arguments: []cli.Argument{fileArg()},
				Action:    run(Clear),
			},
		},
	}
}
