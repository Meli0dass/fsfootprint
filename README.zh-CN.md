<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/logo.svg">
    <img alt="fsfootprint" src="assets/logo.svg" width="480">
  </picture>

  <p><strong>看清文件系统背后的磁盘占用。</strong></p>

  <p>
    <a href="https://github.com/Meli0dass/fsfootprint/actions/workflows/ci.yml"><img src="https://github.com/Meli0dass/fsfootprint/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
    <a href="https://pkg.go.dev/github.com/Meli0dass/fsfootprint"><img src="https://pkg.go.dev/badge/github.com/Meli0dass/fsfootprint.svg" alt="Go Reference"></a>
    <img src="https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white" alt="Go 1.23+">
    <img src="https://img.shields.io/badge/Platform-Linux-FCC624?logo=linux&logoColor=black" alt="Linux">
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="License: Apache-2.0"></a>
  </p>

  <p><a href="README.md">English</a> | <strong>简体中文</strong></p>
</div>

一个挂载点背后，可能藏着多块设备、逻辑卷和 RAID 镜像。`fsfootprint` 沿这些层向下追踪文件系统已分配的空间，回答：**用量落在哪些叶子设备上，镜像又增加了多少占用？**

![LVM 与 RAID1 混合拓扑示意：文件系统已用 100 GiB，其中 70 GiB 落在双盘镜像上，30 GiB 直接映射，三个叶子设备合计分摊 170 GiB。](assets/usage-map.zh-CN.svg)

*图中为示意数值，非实机扫描。本例中，70 GiB 的文件系统用量经过双盘镜像，30 GiB 直接映射，合计 170 GiB。数值采用 `df` 对齐后的分摊口径，不含 MD 元数据开销。*

## 什么时候会用到它？

| 你遇到的情况 | 怎么用 | 结果能帮助你判断什么 |
| :--- | :--- | :--- |
| **LVM 扩容到了另一块 PV。** 这个文件系统的已分配空间，现在分别落在哪些设备上？ | `sudo fsfootprint -v --show-topology /data` | 查看各设备调整前后的分配量和 linear/RAID 映射，核对扩容后的用量分布。 |
| **需要解释复杂存储栈的容量成本。** 哪部分有镜像，副本落在哪里？ | `sudo fsfootprint --show-topology /data` | 将主副本和镜像占用归到叶子设备，为容量评估、存储方案评审提供当前分配情况。 |
| **在 XFS 上做了 reflink 克隆。** 文件变多以后，是否又分配了一整份数据块？ | 克隆前后分别保存 `sudo fsfootprint --json /data` 的结果。 | 比较 `scanned_allocated_bytes` 与各设备的 `raw_used_bytes`；共享物理区间只计一次。对比时应减少其他写入，避免把无关变化算进来。 |

**和现有工具怎样配合：** `df` 给出文件系统用量，`lsblk` 描述设备层级，`fsfootprint` 将用量沿支持的存储层分摊到具体底层设备。它反映当前空间分配，不执行均衡、不测量 I/O 负载，也不能凭这份报告判断磁盘可以安全移除。

**从一个位于受支持 RAW、LVM linear 或 MD RAID0/1/10-near 层上的 `ext4` / `XFS` 挂载点开始：**

```bash
sudo fsfootprint -v --show-topology /data
```

<details>
<summary>展开查看终端示例与统计口径说明</summary>

以下示例展示更简单的双盘 RAID1；不加 `-v --show-topology` 时，会输出这样的简洁表格：

```text
Mountpoint:         /mnt/data (ext4 on /dev/md127)
Filesystem used:    10.00 GiB (df -B1)
Scanned allocated:  10.12 GiB (accounting: df-scaled, ~0.99x)
Physical footprint: 20.00 GiB (primary: 10.00 GiB, mirror: 10.00 GiB)
Backing capacity:   100.00 GiB
Accuracy:           full

DEVICE    USED       DEV_SIZE   DATA+META  UNKNOWN    MIRROR     FOOTPRINT%
/dev/sde  10.00 GiB  50.00 GiB  64.00 MiB  9.94 GiB   0 B        50.0%
/dev/sdg  10.00 GiB  50.00 GiB  0 B        0 B        10.00 GiB  50.0%

Notes:
  - filesystem allocated extents mapped through read-only block topology
  - device usage scaled from 10866267914 scanned allocated bytes to 10737418240 statfs used bytes
  - MD superblock and internal bitmap space are not included
```

- **怎样理解这个结果**：按 `df` 对齐口径，文件系统已用的 `10.00 GiB` 在两个叶子设备上合计分摊为 **`20.00 GiB`**（主副本 `10.00 GiB` + 镜像副本 `10.00 GiB`）。
- **为什么有 `UNKNOWN` 列**：`ext4` 下 `FS_IOC_GETFSMAP` 不为普通文件返回 inode owner，工具保守归入 `UNKNOWN` 而不猜测归属。
- **为什么有 `df-scaled`**：`df` 与 `GETFSMAP` 统计口径存在差异，工具同时保留原始扫描字节（`raw_used_bytes`）与对齐 `df` 后的分摊字节（`used_bytes`）。

</details>

---

## 快速开始（下载 → 校验 → 安装 → 运行）

在 `x86_64`（`amd64`）或 `arm64` Linux 主机直接复制执行：

```bash
VERSION=v1.0.0
ARCH=amd64   # ARM64 服务器请改为 arm64

curl -fsSLO "https://github.com/Meli0dass/fsfootprint/releases/download/${VERSION}/fsfootprint-${VERSION}-linux-${ARCH}"
curl -fsSLO "https://github.com/Meli0dass/fsfootprint/releases/download/${VERSION}/SHA256SUMS"
sha256sum -c --ignore-missing SHA256SUMS
sudo install -m 0755 "fsfootprint-${VERSION}-linux-${ARCH}" /usr/local/bin/fsfootprint

fsfootprint --version
sudo fsfootprint /data
```

> **分析范围提示**：传入子目录（例如 `sudo fsfootprint /data/logs`）时，分析范围是它所在的**整个挂载文件系统**（`/data`），而不是单个目录的大小。也支持直接传入块设备路径（如 `sudo fsfootprint /dev/mapper/vg-data` 或 `sudo fsfootprint /dev/md127`）。

### 其他安装方式

- **Go 工具链（`Go 1.23+`）**：
  ```bash
  go install github.com/Meli0dass/fsfootprint/cmd/fsfootprint@v1.0.0
  ```
- **从源码编译并安装**：
  ```bash
  git clone https://github.com/Meli0dass/fsfootprint.git
  cd fsfootprint
  make build
  sudo make install          # 默认安装到 /usr/local/bin/fsfootprint（可通过 PREFIX=/usr 覆盖）
  ```
- **离线 / 容器分发**：官方产物采用 `CGO_ENABLED=0` 静态编译，不依赖 `dmsetup`、`mdadm` 等外部命令。

---

## V1 支持矩阵与验证证据

- **文件系统**：`ext4`、`XFS`（基于 `FS_IOC_GETFSMAP` 物理 extent 扫描，支持 `reflink` 共享区段去重及 `FMH_OF_DEV_T` 主数据设备过滤）
- **块设备层**（支持任意深度只读递归组合）：
  - `RAW` 物理磁盘 / 分区
  - `DM linear` / `LVM linear`（单段与跨多 PV 分段；基于 `/dev/mapper/control` `DM_TABLE_STATUS` 只读查询，遇非 `linear` target 严格 fail-closed 且不回显敏感参数）
  - `MD RAID0`（等容量与不等容量 strip-zone 映射，`original` / `alternate` layout）
  - `MD RAID1`（区分主数据与 `mirror` 副本）
  - `MD RAID10 near`（`far_copies=1`、`far_offset=0`，支持奇/偶数成员盘与成员故障降级）
- **验证证据**：详见 [Verification Matrix](docs/verification-matrix.md) 与 [GitHub Actions CI](https://github.com/Meli0dass/fsfootprint/actions/workflows/ci.yml)（`integration` 任务会在每次推送 `main` 时在真实环境运行 `FSFOOTPRINT_STRICT_INTEGRATION=1` 的 loop 集成测试与底层镜像魔数校验）。

---

## 统计口径说明：原始扫描 vs `df` 对齐

| 概念 | JSON 字段 | 来源 |
| :--- | :--- | :--- |
| **文件系统已用空间** | `filesystem_used_bytes` | `statfs`（`blocks - bfree`，与 `df -B1` 的 `Used` 一致） |
| **原始扫描分配量** | `scanned_allocated_bytes` | `FS_IOC_GETFSMAP` 返回的非空闲物理区间去重并集 |
| **单盘校准前原始映射** | `devices[].raw_used_bytes` | 按块设备映射后、对齐 `df` 前的字节数 |
| **单盘 `df` 分摊占用** | `devices[].used_bytes` | 对齐到 `df` 后的分摊值（`accounting_mode`: `unscaled` / `df-scaled`） |

### 双向校准算例

1. **`ext4`（常见向下校准，`accounting_mode: df-scaled`）**：
   - `GETFSMAP` 会扫出部分 `statfs`/`df` 不计入的内部元数据 extent。
   - 若扫得 `100 MiB`（`sda` `60 MiB`、`sdb` `40 MiB`），而 `df -B1` 为 `80 MiB`：`raw_used_bytes` 保留 `60 MiB` / `40 MiB`，`used_bytes` 按 `× 80/100` 校准为 `48 MiB` / `32 MiB`。
2. **`XFS`（常见向上校准，`accounting_mode: df-scaled`）**：
   - `XFS` `statfs` 不计内部日志，同时会在 `bfree` 中扣除内核预留块（reserve pool、per-AG 预留），因此 `df` `Used` 可能大于 `GETFSMAP` 扫描总量。
   - 若在 LVM `linear`（`sda8`）上扫得 `200 MiB`，而 `df -B1` 为 `220 MiB`：`raw_used_bytes` 保留 `200 MiB`，`used_bytes` 按 `× 220/200` 分摊为 `220 MiB`。

### 边界与不适用场景

- 遇 `dm-crypt`、`dm-thin`、LVM `striped`、RAID10 `far`/`offset`、RAID4/5/6 时直接报错退出（fail-closed），不猜测映射。
- 不统计历史累计磁盘写入量、已删除未 discard 的残留扇区，或 MD superblock / internal bitmap 自身开销。

---

## CLI 参数与自动化契约

> **自动化约定**：默认文本表格与 `--bytes` 面向人工阅读与终端排查（`--bytes` 仅切回纯字节数字，不承诺固定列布局）。**脚本与 operator 集成请统一使用 `--json`（`schema_version: 1`）。**

```bash
sudo fsfootprint /data                       # 默认人类可读摘要 + 表格 + Notes
sudo fsfootprint --format tree /data         # 终端带用量的块拓扑树（包含 0 B 未分配 PV）
sudo fsfootprint --format mermaid /data --output topology.mmd  # 导出 Mermaid flowchart LR 拓扑用量图
sudo fsfootprint --format svg /data --output topology.svg      # 导出自包含 SVG 拓扑用量图
sudo fsfootprint -v /data                    # 额外显示 RAW_USED（校准前扫描值）与设备 ID
sudo fsfootprint --bytes /data               # 在非 JSON 模式下以纯字节显示
sudo fsfootprint --show-topology /data       # 展示块设备拓扑节点与 topology_edges 边流量
sudo fsfootprint --show-extents /data        # 展示扫描到的文件系统 extent
sudo fsfootprint --json /data                # 稳定 JSON 输出（等价于 --format json，schema_version: 1）
sudo fsfootprint --help                      # 查看详细字段口径说明与示例
man fsfootprint                              # make install 后查看完整手册页
```

- **`FOOTPRINT%` 列 / `of footprint` 后缀**：计算公式为 `used_bytes / physical_footprint_bytes × 100%`（分母为底层所有叶子设备物理占用之和，而非物理盘总容量或 `reflink` 压缩率）。
- **`DEV_SIZE` 与 `Backing capacity`**：展示单块叶子盘/分区的总容量以及底层所有叶子设备容量总和（包含 `0 B` 未分配 PV）。
- **JSON `topology_edges`**：仅在传入 `--show-topology`（或 Go SDK `fsfootprint.WithTopology()`）时返回，默认精简 JSON 中省略（`omitempty`）。

<details>
<summary>示例：<code>sudo fsfootprint --format tree /data</code>（LVM 跨 RAID1 + 直连盘 + 空闲 PV）</summary>

```text
Mountpoint:         /data (xfs on /dev/mapper/vg-data)
Filesystem used:    100.00 GiB (df -B1)
Scanned allocated:  100.00 GiB (accounting: unscaled)
Physical footprint: 170.00 GiB (primary: 100.00 GiB, mirror: 70.00 GiB)
Backing capacity:   400.00 GiB
Accuracy:           full

/data (xfs)  [100.00 GiB logical -> 170.00 GiB physical footprint]
└── /dev/mapper/vg-data (dm linear)
    ├── /dev/md1 (md raid1)  70.00 GiB (primary)
    │   ├── /dev/sda (raw, 100.00 GiB)  70.00 GiB (primary, 41.2% of footprint)
    │   └── /dev/sdb (raw, 100.00 GiB)  70.00 GiB (mirror, 41.2% of footprint)
    ├── /dev/sdc (raw, 100.00 GiB)  30.00 GiB (primary, 17.6% of footprint)
    └── /dev/sdd (raw, 100.00 GiB)  0 B (unallocated, 0.0% of footprint)
```

</details>

---

## 作为 Go 第三方库使用

```bash
go get github.com/Meli0dass/fsfootprint@v1.0.0
```

```go
res, err := fsfootprint.Analyze(context.Background(), "/mnt/data", fsfootprint.WithTopology())
```

详细示例与开发命令见 [README.md](README.md)，贡献规范见 [CONTRIBUTING.md](CONTRIBUTING.md)（Apache-2.0 + DCO）。
