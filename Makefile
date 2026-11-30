BINARY := gmh
GO     ?= go

.PHONY: all build doc check-doc clean

# 默认目标：构建 + 同步 README
all: build doc

# 构建二进制（go build 有缓存，反复执行也很快）
build:
	$(GO) build -o $(BINARY) .

# 把 ./gmh -h 的输出同步进 README.md
doc: build
	python3 script/update-usage.py

# CI 用：生成后若 README 有改动则失败，提醒开发者提交
check-doc: doc
	@git diff --exit-code -- README.md \
		|| (echo "README.md 已过期，请运行 make doc 并提交" && exit 1)

clean:
	rm -f $(BINARY)