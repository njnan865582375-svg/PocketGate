# PocketGate

**Android 原生进程内运行的 OpenAI 兼容反向代理网关。** 单一静态二进制，零第三方依赖，`arm64` 体积约 5.7 MB，RSS 常驻十几 MB。

[![Go Version](https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat-square&logo=go)](https://go.dev)
[![License](https://img.shields.io/badge/License-MIT-green?style=flat-square)](LICENSE)
[![Platform](https://img.shields.io/badge/Android-7.0%2B%20(API%2024)-3DDC84?style=flat-square&logo=android)](#)
[![Dependencies](https://img.shields.io/badge/dependencies-0-brightgreen?style=flat-square)](go.mod)

---

## 架构

```
┌────────────────────────── Android App Process ──────────────────────────┐
│                                                                          │
│  ┌──────────────┐    startService()    ┌───────────────────────────┐   │
│  │ MainActivity │ ───────────────────▶ │  GatewayService (FGS)    │   │
│  │  (Java UI)   │ ◀─────────────────── │  exec nativeLibraryDir/  │   │
│  └──────┬───────┘   HTTP /api/state    │  libpocketgate.so        │   │
│         │                              └────────────┬──────────────┘   │
│         │                                           │ fork+exec          │
│         │                              ┌────────────▼──────────────┐   │
│         │                              │  Go binary (child process)│   │
│         │                              │  0.0.0.0:8787             │   │
│         └─────────────────────────────▶│  /v1/chat/completions    │   │
│                                        │  /v1/models              │   │
│                                        │  /api/state               │   │
│                                        └────────────┬──────────────┘   │
└─────────────────────────────────────────────────────┼──────────────────┘
                                                      │ HTTPS
                                          ┌───────────▼─────────────┐
                                          │  OpenAI-compatible API   │
                                          │  DeepSeek / OpenAI / …  │
                                          └─────────────────────────┘
```

### 核心技术点

**1. 原生库目录执行绕过 W^X 限制**

Android 10+ 对应用私有目录 (`files/`, `cache/`) 实施不可执行挂载 (`noexec`)。PocketGate 将 Go 二进制以 `lib/arm64-v8a/libpocketgate.so` 命名打包，利用 `ApplicationInfo.nativeLibraryDir` 指向的系统挂载路径（`/data/app/.../lib/arm64/`，允许 `execve`）直接执行子进程。APK 内 `.so` 以 `STORED`（不压缩）方式存放并经 `zipalign -p 4` 对齐，满足安装器直接映射的要求。

**2. `GOOS=android` 交叉编译**

Go 运行时使用 `CGO_ENABLED=0 GOOS=android GOARCH=arm64` 编译，产出 ELF 的 `PT_INTERP` 为 `/system/bin/linker64`，匹配 Android Bionic 动态链接器；若以 `GOOS=linux` 编译则指向 glibc 的 `ld-linux-aarch64.so.1`，在 Android 上 `execve` 必定失败。

**3. 自定义 DNS 解析器**

Android 不提供 `/etc/resolv.conf`，Go 标准库的纯 Go 解析器在无配置时回退至 `127.0.0.1:53`，在 Android 上不可达。PocketGate 通过 `ConnectivityManager.getLinkProperties().getDnsServers()` 读取当前网络的 DNS 服务器，经环境变量 `POCKETGATE_DNS` 注入子进程，在 Go 侧构造自定义 `net.Resolver.Dial` 函数指向这些服务器，并轮询实现基础容错。

**4. 前台服务托管**

`GatewayService` 以 `startForeground()` 维持进程优先级，`START_STICKY` 策略确保被系统回收后自动重启。子进程 stdout 重定向至 `gateway.log`，Activity 通过 HTTP 轮询 `/api/state`（2.5 s 间隔）获取运行时指标。

**5. SSE 流式透传**

对 `stream: true` 的请求，使用 `http.ResponseController.Flush()` 逐 chunk 下推，不缓冲不拼接，保持上游 token 流时序。传输层禁用代理、`ResponseHeaderTimeout` 120 s、无总超时以适配长生成。

**6. 模型路由**

三级解析：`aliases` 别名 → `<provider>/<model>` 显式限定 → 遍历各服务商 `models` 列表匹配 → 回退至 `default` 服务商。被禁用（`enabled: false`）的服务商在所有层级均不可达。

---

## 功能

| 模块 | 实现 |
|---|---|
| `/v1/chat/completions` | 非流式 + SSE 流式透传，Body 上限 16 MiB |
| `/v1/models` | 聚合上游 `/v1/models` + 别名，60 s 内存缓存 |
| 服务商管理 | 增删、启用/禁用、设默认；运行时热重载 |
| 鉴权 | `Bearer` / `x-api-key`；回环地址可配置免鉴权 |
| 运行时指标 | 请求数、错误数、最近延迟、按模型分布 |
| 可配置项 | 监听端口、本机 Token，变更后自动重启子进程 |
| 协议 | 仅 OpenAI Chat Completions（Anthropic Messages 在路线图） |

---

## 构建

### 依赖

```
go ≥ 1.22
JDK ≥ 17 (javac)
aapt, dalvik-exchange (dx), zipalign, apksigner
android.jar (API 28)
```

```bash
# Android 平台包（提供 android.jar）
# Debian/Ubuntu: apt install android-sdk-platform-23 或下载 platform-28_r06.zip

# 编译二进制（输出至 ~/.pocketgate/）
./build.sh

# 打包 APK（输出至 android/PocketGate-debug.apk）
cd android && ANDROID_JAR=/path/to/android.jar ./build-apk.sh
```

构建脚本自动完成：Go 交叉编译 → `aapt` 资源编译 → `javac` → `dx` 字节码转换 → ZIP 合并（`.so` STORED）→ `zipalign` → `apksigner` v1+v2+v3 签名。

### 签名

首次构建自动生成自签名 keystore（`~/.pocketgate/pocketgate.keystore`，RSA 2048，有效期 10000 天）。生产发布请替换为自有证书。

---

## 配置

`config.json`（Android 端位于应用 `files/` 目录，Linux 端位于 `~/.pocketgate/`）：

```json
{
  "addr": "0.0.0.0:8787",
  "local_token": "pg-xxxxxxxxxxxxxxxxxxxx",
  "allow_no_key": true,
  "default": "deepseek",
  "providers": [
    {
      "name": "deepseek",
      "type": "openai",
      "base_url": "https://api.deepseek.com",
      "api_key": "sk-...",
      "enabled": true,
      "models": ["deepseek-chat", "deepseek-reasoner"]
    }
  ],
  "aliases": {
    "fast": "deepseek/deepseek-chat"
  }
}
```

| 字段 | 说明 |
|---|---|
| `addr` | 监听地址；`0.0.0.0` 允许局域网访问 |
| `local_token` | 客户端访问本网关的 Bearer Token |
| `allow_no_key` | `true` 时回环来源免鉴权 |
| `providers[].enabled` | `false` 时该服务商完全不可路由 |
| `providers[].models` | 显式注册模型名；`/v1/models` 仍会尝试向上游拉取 |

---

## Linux / Termux 运行

```bash
./build.sh
~/.pocketgate/pocketgate -c ~/.pocketgate/config.json
```

控制脚本：

```bash
./pg start | stop | restart | status | state | log | url | config
```

---

## 项目结构

```
.
├── main.go            # 入口、HTTP 路由、PID 管理、CLI 子命令
├── config.go          # Provider 模型、三级路由解析
├── proxy.go           # 反向代理、SSE 透传、鉴权
├── models.go          # /v1/models 聚合与缓存
├── dns.go             # Android 自定义 DNS 解析器
├── stats.go           # 运行时指标（日切、按模型聚合）
├── panel.go           # /api/state、嵌入式面板
├── panel/index.html   # Web 面板（嵌入二进制）
├── pg                 # 进程控制脚本
├── build.sh           # Go 编译
└── android/
    ├── AndroidManifest.xml
    ├── build-apk.sh   # 完整 APK 构建流水线
    ├── res/           # Material 风格资源（纯 XML，无 AppCompat）
    └── src/com/pocketgate/
        ├── MainActivity.java     # 原生 UI、服务商 CRUD
        └── GatewayService.java  # 前台服务、子进程托管、DNS 注入
```

---

## 路线图

- [ ] Anthropic Messages API 双向协议转换
- [ ] 请求日志持久化（JSONL / SQLite）
- [ ] 多服务商故障转移与加权负载
- [ ] `/v1/embeddings`、`/v1/responses`
- [ ] CI：GitHub Actions 自动构建 Release APK

---

## 说明

本项目仅作为协议转发管道，不内置任何上游凭据，不对上游服务的使用条款负责。使用者需自行确保对所配置服务商的访问符合其服务条款。

## 许可

[MIT](LICENSE)
