GMH(GO-MY-HTTP)
=================

用GO语言实现所有需要的HTTP工具, 使用`gmh -h`查看所有支持的功能.

<!-- BEGIN USAGE -->
```text
NAME:
   gmh - All-in-one HTTP utility toolkit

USAGE:
   gmh [global options] [command [command options]]

AUTHOR:
   LiZeC

COMMANDS:
   server, s  Start an HTTP or UDP echo server
   curl       Send HTTP requests to one or multiple URLs
   dns        Perform DNS lookup
   tcping     Probe TCP port connectivity
   udping     Measure UDP echo latency
   uuid       Generate a UUID
   json       Validate and format JSON
   mem        Perform a memory stability test
   strcnt     Count string length, English and non-English characters
   spf        Split input from stdin into multiple files by line count
   unique     Remove duplicates lines from Stdin
   strlist    Build a string list with specified separator and wrapping characters
   replace    Replace all occurrences of OLD with NEW in input
   case       Convert variable names between different case styles
   test       Run all tests with the `go-my-test:` tag.
   time       Time and timestamp conversion tool
   mck        Check if local git branches are merged into master
   codec      Convert data between raw, base64 (b64), and hex formats
   latency    Measure HTTP latency (connection and request duration)
   cpu        Benchmark CPU throughput (single-core and multi-core)
   png        embed/extract custom chunks in PNG files
   aes        AES-256-GCM encrypt/decrypt with PBKDF2-derived key (PEM-armored)
   help, h    Shows a list of commands or help for one command

GLOBAL OPTIONS:
   --help, -h  show help
```
<!-- END USAGE -->

启动Shell补全
-------------

本则能少输入几个字母, 就少输入几个字母的原则, 可以开启代码补全, 具体可查看`completion`指令的帮助

```bash
liuzheng@LUCASLLIU-MC1 Documents % gmh completion --help
NAME:
   gmh completion - Output shell completion script for bash, zsh, fish, or Powershell

USAGE:
   gmh completion [options]

DESCRIPTION:
   Output shell completion script for bash, zsh, fish, or Powershell.
   Source the output to enable completion.

   # .bashrc
   source <(gmh completion bash)

   # .zshrc
   source <(gmh completion zsh)

   # fish
   gmh completion fish > ~/.config/fish/completions/gmh.fish

   # Powershell
   Output the script to path/to/autocomplete/gmh.ps1 an run it.
```


对于`bash`和`zsh`来说, 只需要在对应的配置文件中加入一行指令即可.




依赖项目文档
------------

- [urfave/cli](https://cli.urfave.org/v3/getting-started/)