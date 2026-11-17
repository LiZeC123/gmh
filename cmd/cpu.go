// 它在固定时长内执行串行的整数依赖链，统计单核与全核完成的迭代次数，
// 作为 CPU 算力的粗略相对指标。
package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/urfave/cli/v3"
)

// NewCommand 返回 "cpu" 子命令。
// 说明文本（Usage/Description/Flag Usage）使用英文，便于 CLI 用户阅读。
func CPUBenchmarkCommand() *cli.Command {
	return &cli.Command{
		Name:  "cpu",
		Usage: "Benchmark CPU throughput (single-core and multi-core)",
		Description: "Runs a deterministic serial dependency chain of integer " +
			"operations for a fixed duration and reports how many iterations " +
			"completed on one core and on all cores. The iteration counts are " +
			"relative indicators; they are most meaningful when compared on " +
			"the same machine and Go build.",
		Flags: []cli.Flag{
			&cli.DurationFlag{
				Name:    "duration",
				Aliases: []string{"d"},
				Value:   2 * time.Second,
				Usage:   "Duration of each measurement (single-core and multi-core)",
			},
			&cli.IntFlag{
				Name:    "workers",
				Aliases: []string{"w"},
				Value:   0,
				Usage:   "Number of goroutines for the multi-core test (0 = GOMAXPROCS)",
			},
			&cli.BoolFlag{
				Name:  "warmup",
				Value: true,
				Usage: "Run a short warm-up pass before measuring",
			},
		},
		Action: runCPU,
	}
}

// runCPU 解析参数、执行测量并打印结果。
func runCPU(_ context.Context, cmd *cli.Command) error {
	duration := cmd.Duration("duration")
	if duration <= 0 {
		return fmt.Errorf("--duration must be positive, got %v", duration)
	}

	workers := int(cmd.Int("workers"))
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}

	out := writer(cmd)

	// 热身：取测量时长的 1/5，上限 300ms，避免短测试被热身占用太多时间。
	if cmd.Bool("warmup") {
		warm := duration / 5
		if warm > 300*time.Millisecond {
			warm = 300 * time.Millisecond
		}
		if warm > 0 {
			fmt.Fprintf(out, "Warming up for %v...\n\n", warm.Round(time.Millisecond))
			_ = singleCore(warm)
		}
	}

	fmt.Fprintf(out, "GOMAXPROCS=%d  NumCPU=%d  duration=%v  workers=%d\n\n",
		runtime.GOMAXPROCS(0), runtime.NumCPU(), duration, workers)

	start := time.Now()
	singleIters := singleCore(duration)
	singleElapsed := time.Since(start)

	start = time.Now()
	multiIters := multiCoreN(duration, workers)
	multiElapsed := time.Since(start)

	singleRate := float64(singleIters) / singleElapsed.Seconds()
	multiRate := float64(multiIters) / multiElapsed.Seconds()

	var speedup float64
	if singleIters > 0 {
		speedup = float64(multiIters) / float64(singleIters)
	}

	// 迭代次数用 K/M/G/T 格式化，便于阅读。
	fmt.Fprintf(out, "Single-core : %10s iters  %10.2f Mops/s  (%v)\n",
		formatCount(singleIters), singleRate/1e6, singleElapsed.Round(time.Millisecond))
	fmt.Fprintf(out, "Multi-core  : %10s iters  %10.2f Mops/s  (%v, %d workers)\n",
		formatCount(multiIters), multiRate/1e6, multiElapsed.Round(time.Millisecond), workers)
	fmt.Fprintf(out, "Speedup     : %.2fx (ideal %.0fx)\n", speedup, float64(workers))
	return nil
}

// formatCount 把大整数格式化成带 K/M/G/T 后缀的人类可读字符串，采用 1000 进制。
func formatCount(n uint64) string {
	switch {
	case n >= 1_000_000_000_000:
		return fmt.Sprintf("%.2fT", float64(n)/1e12)
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.2fG", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.2fK", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// writer 解析输出流，依次回退到 cmd.Writer、根命令 Writer、os.Stdout。
func writer(cmd *cli.Command) io.Writer {
	if cmd.Writer != nil {
		return cmd.Writer
	}
	if r := cmd.Root(); r != nil && r.Writer != nil {
		return r.Writer
	}
	return os.Stdout
}

// ---------------------------------------------------------------------------
// CPU 探测内部实现
// ---------------------------------------------------------------------------

// cpuSink 是全局副作用变量，阻止编译器把基准循环当作死代码优化掉。
var cpuSink uint64

// cpuTimeCheckInterval 控制每次检查时间之间执行的迭代次数。
// 1<<14 次迭代可以把 time.Now()（~20-30ns）的开销摊薄到 ~0.1%-0.2%。
const cpuTimeCheckInterval = 1 << 14

// cpuSpin 是一段完全串行、无分支的整数混合运算。
// 每次迭代都依赖上一次的结果，编译器无法向量化或重排，可作为 ALU 吞吐的稳定代理。
func cpuSpin(x uint64) uint64 {
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	x += 0x9e3779b97f4a7c15
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	return x
}

// cpuBurn 一直计算到 deadline，返回迭代次数与最终状态。
func cpuBurn(deadline time.Time, seed uint64) (iters, final uint64) {
	x := seed
	for {
		for i := 0; i < cpuTimeCheckInterval; i++ {
			x = cpuSpin(x)
		}
		iters += cpuTimeCheckInterval
		if time.Now().After(deadline) {
			break
		}
	}
	return iters, x
}

// singleCore 用单个 goroutine 满负荷跑 d 时长，返回迭代次数。
func singleCore(d time.Duration) uint64 {
	deadline := time.Now().Add(d)
	iters, x := cpuBurn(deadline, 0x243F6A8885A308D3)
	cpuSink = x
	return iters
}

// multiCoreN 启动 workers 个 goroutine 同时跑 d 时长，返回所有迭代次数之和。
func multiCoreN(d time.Duration, workers int) uint64 {
	if workers < 1 {
		workers = 1
	}
	// deadline 在启动 goroutine 前确定；启动开销（几十微秒）会让实际运行
	// 略短于 d，对 1 秒以上的测量可忽略。
	deadline := time.Now().Add(d)

	// 每个 worker 写自己的槽位，避免 false sharing 与数据竞争。
	iters := make([]uint64, workers)
	final := make([]uint64, workers)

	var wg sync.WaitGroup
	var ready sync.WaitGroup
	ready.Add(1) // 用作起跑栅栏，让所有 worker 尽量同时开始
	wg.Add(workers)

	for i := 0; i < workers; i++ {
		go func(i int) {
			defer wg.Done()
			ready.Wait()
			// 每个 worker 用不同种子，避免运算序列完全一致。
			seed := uint64(i+1) * 0x9E3779B97F4A7C15
			iters[i], final[i] = cpuBurn(deadline, seed)
		}(i)
	}

	ready.Done()
	wg.Wait()

	var total, acc uint64
	for i := range iters {
		total += iters[i]
		acc ^= final[i]
	}
	cpuSink = acc
	return total
}
