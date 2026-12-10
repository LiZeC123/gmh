package cmd

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/urfave/cli/v3"
	"golang.org/x/term"

	"golang.org/x/crypto/pbkdf2"
)

const aesPEMType = "ENCRYPTED BLOCK"

// AESCommand 返回 AES-256-GCM 加解密子命令组。
// 加密：stdin 明文 -> stdout PEM 密文；解密：stdin PEM 密文 -> stdout 明文。
func AESCommand() *cli.Command {
	return &cli.Command{
		Name:  "aes",
		Usage: "AES-256-GCM encrypt/decrypt with PBKDF2-derived key (PEM-armored)",
		Commands: []*cli.Command{
			aesEncryptCommand(),
			aesDecryptCommand(),
		},
	}
}

func aesEncryptCommand() *cli.Command {
	return &cli.Command{
		Name:      "encrypt",
		Usage:     "Encrypt stdin plaintext, write PEM-armored ciphertext to stdout",
		ArgsUsage: " ",
		Flags: []cli.Flag{
			&cli.IntFlag{
				Name:  "iter",
				Value: AESIterDefault,
				Usage: "PBKDF2-HMAC-SHA256 iteration count",
			},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			plaintext, err := io.ReadAll(os.Stdin)
			if err != nil {
				return fmt.Errorf("read stdin: %w", err)
			}
			pass, err := ReadPassphrase(true)
			if err != nil {
				return err
			}
			blob, err := AESSeal(pass, plaintext, c.Int("iter"))
			if err != nil {
				return err
			}
			return pem.Encode(os.Stdout, &pem.Block{Type: aesPEMType, Bytes: blob})
		},
	}
}

func aesDecryptCommand() *cli.Command {
	return &cli.Command{
		Name:      "decrypt",
		Usage:     "Decrypt PEM-armored ciphertext from stdin, write plaintext to stdout",
		ArgsUsage: " ",
		Action: func(ctx context.Context, c *cli.Command) error {
			input, err := io.ReadAll(os.Stdin)
			if err != nil {
				return fmt.Errorf("read stdin: %w", err)
			}
			block, _ := pem.Decode(input)
			if block == nil {
				return fmt.Errorf("no PEM block found (expecting -----BEGIN %s-----)", aesPEMType)
			}
			if block.Type != aesPEMType {
				return fmt.Errorf("unexpected PEM block type %q (want %q)", block.Type, aesPEMType)
			}
			pass, err := ReadPassphrase(false)
			if err != nil {
				return err
			}
			plaintext, err := AESOpen(pass, block.Bytes)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(plaintext)
			return err
		},
	}
}

const (
	AESMagic       = "GMH!"
	AESVersion     = byte(1)
	AESSaltLen     = 16
	AESNonceLen    = 12
	AESKeyLen      = 32
	AESIterDefault = 600000
	// magic(4) + version(1) + iter(4) + salt(16)
	AESHeaderLen = 4 + 1 + 4 + AESSaltLen
)

var (
	// ErrAuthFailed 故意不区分"密码错"和"密文被改"。
	ErrAuthFailed = errors.New("authentication failed (wrong passphrase or corrupted ciphertext)")
	// ErrFormat 表示输入不是本工具产出的封装。
	ErrFormat = errors.New("unrecognized ciphertext format")
)

// AESSeal 用 passphrase 派生密钥并加密 plaintext。
// 返回完整二进制封装：header | nonce | ciphertext | tag。
func AESSeal(pass, plaintext []byte, iter int) ([]byte, error) {
	if iter <= 0 {
		return nil, fmt.Errorf("invalid PBKDF2 iteration count: %d", iter)
	}

	salt := make([]byte, AESSaltLen)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	nonce := make([]byte, AESNonceLen)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	header := make([]byte, AESHeaderLen)
	copy(header[0:4], AESMagic)
	header[4] = AESVersion
	binary.BigEndian.PutUint32(header[5:9], uint32(iter))
	copy(header[9:], salt)

	key := pbkdf2.Key(pass, salt, iter, AESKeyLen, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	out := make([]byte, 0, AESHeaderLen+AESNonceLen+len(plaintext)+aead.Overhead())
	out = append(out, header...)
	out = append(out, nonce...)
	out = aead.Seal(out, nonce, plaintext, header) // header 作为 AAD
	return out, nil
}

// AESOpen 解析二进制封装并解密。header 作为 AAD 参与认证。
func AESOpen(pass, blob []byte) ([]byte, error) {
	if len(blob) < AESHeaderLen+AESNonceLen {
		return nil, ErrFormat
	}
	if string(blob[0:4]) != AESMagic {
		return nil, ErrFormat
	}
	if blob[4] != AESVersion {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrFormat, blob[4])
	}
	iter := binary.BigEndian.Uint32(blob[5:9])
	if iter == 0 {
		return nil, fmt.Errorf("%w: invalid iteration count", ErrFormat)
	}

	header := blob[:AESHeaderLen]
	salt := blob[9:AESHeaderLen]
	nonce := blob[AESHeaderLen : AESHeaderLen+AESNonceLen]
	ct := blob[AESHeaderLen+AESNonceLen:]

	key := pbkdf2.Key(pass, salt, int(iter), AESKeyLen, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	pt, err := aead.Open(nil, nonce, ct, header)
	if err != nil {
		return nil, ErrAuthFailed
	}
	return pt, nil
}

// ReadPassphrase 优先读 GMH_PASSPHRASE；Unix 下若无则从 /dev/tty 交互式读取。
// Windows 下不提供交互式读取，必须使用环境变量。
func ReadPassphrase(confirm bool) ([]byte, error) {
	if env := os.Getenv("GMH_PASSPHRASE"); env != "" {
		return []byte(env), nil
	}

	if runtime.GOOS == "windows" {
		return nil, errors.New(
			"passphrase required: interactive input is not supported on Windows; " +
				"set GMH_PASSPHRASE environment variable")
	}

	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/tty: %w (set GMH_PASSPHRASE to skip interactive prompt)", err)
	}
	defer tty.Close()

	fmt.Fprint(tty, "Enter passphrase: ")
	p1, err := term.ReadPassword(int(tty.Fd()))
	if err != nil {
		return nil, fmt.Errorf("read passphrase: %w", err)
	}
	fmt.Fprintln(tty)

	if !confirm {
		return p1, nil
	}

	fmt.Fprint(tty, "Confirm passphrase: ")
	p2, err := term.ReadPassword(int(tty.Fd()))
	if err != nil {
		return nil, fmt.Errorf("read passphrase confirmation: %w", err)
	}
	fmt.Fprintln(tty)

	if !bytes.Equal(p1, p2) {
		return nil, errors.New("passphrases do not match")
	}
	return p1, nil
}
