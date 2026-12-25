# 用药管理（MedCare）

把每一次吃药、打针、输液都记清楚，家人可以一起管。

面向用药人与监护人的协作式用药本：药品库存、用药计划、到点提醒、打卡记录、处方识别与依从性统计。
当前版本 **v0.8.0**，已在飞牛 NAS 真机安装并完成通知渠道、处方识别与剂量更正的联调。

## 它解决什么问题

按医嘱长期吃药、打针、输液时，最容易出的问题不是"不知道要做什么"，而是：

- 到点忘了 —— 应用按计划提前、到点、逾期分三级提醒，直到完成或明确跳过；
- 做完没记 —— 一键打卡，误点可撤销，库存自动扣减；
- 剩多少不清楚 —— 批次库存 + 有效期 + 低库存预警；
- 复诊说不清 —— 完成率、漏服次数、按药品与时段分布，都能下钻到具体记录。

**它不做医疗建议**：不提供诊断、用药建议或剂量推荐，所有计划都由用户按医嘱录入。

## 基本信息

| 项目 | 值 |
|---|---|
| 应用名 | **用药管理** |
| 核心概念 | **用药本**（一本 = 一位用药人 / 一段照护关系） |
| 仓库 | medcare |
| 飞牛包名 | techfunway-medcare |
| 默认端口 | 8913 |
| 技术栈 | smallgo 框架实例 + Go/Gin/GORM/SQLite + Vue 3/TypeScript/Vite |
| 前端 | 全新设计系统（5 套配色 × 亮暗），不复用 smallgo 主题 |
| 当前版本 | v0.8.0 |
| 真机 | 飞牛 NAS（x86 与 ARM 两台），v0.1.0 起连续升级验证到 v0.8.0 |

## 功能一览

### 用药本与协作

- 一个账号可创建/加入多个用药本，顶部一键切换；
- 邀请链接、6 位邀请码、二维码三种加入方式；
- 管理员 / 监护人 / 成员三级权限：管理员由创建人担任并可转交；成员默认只能查看与「提醒用药」；
- **权限逐格勾选**：管理员决定谁是用药人，并对每位成员按「模块 × 动作」勾选——用药记录、药品与库存、用药计划、处方识别、图片资料、统计与日志、成员与邀请，
  每块都能单独决定能不能**看**、能不能**新增 / 修改 / 删除**（用药记录另有「点提醒」「点完成」两格）。勾了才有，不勾就没有：没勾查看，那一页连进都进不去。
  老人、孕妇、学生用药人各有搭手的人，把对应的格勾给实际动手的家人；另有「只读 / 帮忙照看 / 管药与计划 / 全部」四个预设可一键套用。

- 每位成员配置自己的通知渠道与订阅开关。

### 药品与库存

- 药品基础信息与库存分开：药品详情页分「基本信息 / 库存 / 出入库明细」三个标签；
- 药品、批次、入库（包装数 × 每包装含量）、盘点、调整、丢弃；
- 出入库明细记录**入库来源**（药店购买 / 医院开具 / 其他）与**录入来源**（手动 / 药盒 / 缴费单 / 处方 / 完成用药 / 盘点）；
- 完成用药时按「先到期先出」扣减批次并记出库，撤销按原明细恢复；识别导入、手动入库、处方确认都自动入库；
- 低库存阈值、临期预警天数可分别设置，首页与药品页都有提醒。

### 计划与执行

- 频率：每天、每 N 天、每周指定星期、每 N 小时；一条计划可设多个时间点；
- 长期计划与固定疗程都支持，保存前可预览未来 7 天；
- 今日按早上/中午/下午/晚上/夜间分组，逾期置顶；
- 结果：完成、撤销、漏服（手动 + 日终自动）、医生调整、自己调整、稍后提醒；
- 调整记录改前改后，历史记录不会被覆盖。

### 拍照识别与单据导入

- 药品页「拍照识别」支持三种单据：**药品包装盒**、**门诊收费凭据**、**处方笺**；
- 药盒读出名称、规格、厂家、有效期、包装内数量；缴费单按「逐条提取」把单子上的每种药都列出来，可勾选、全选、逐条修改后批量导入；
- **处方笺** → 生成每天几点的用药计划；**药盒 / 收费凭据** → 只建药品并按单据数量入库，不排计划；
- 逐项人工核对后才落库，低置信度字段会标「请核对」；批量导入走事务，建药品、写批次、记库存流水一次完成；
- 识别历史按单据类型区分标题，可点开重新核对，失败的记录一键重试；
- 原图默认不保存，可选加密留存。
- 识别服务配置支持不保存先测连接、先拉模型列表，模型可直接下拉选择。

### 提醒

| 渠道 | 说明 |
|---|---|
| 站内 | 通知中心 + 实时浮层，多端同步 |
| 邮件 | SMTP（465 SSL / 587 STARTTLS / 25），系统级配置 |
| 钉钉 | 群机器人 Webhook，支持加签与自定义关键词 |
| 飞书 | 群机器人 Webhook，支持签名与自定义关键词 |

- 提前提醒、到点提醒、逾期升级（默认 +15、+60 分钟）、每日总结；
- 按成员 fan-out，同一成员 90 秒内合并成一条；
- 失败按 1/2/4/8/16 分钟退避重试，投递日志可查可重试。

### 地点

- 居家、诊所、医院、药房、其他；计划可绑定地点；
- 某天临时换地方只改这一次，不影响后续；
- 事件卡片显示地址，支持复制与地图打开。

### 统计

- 完成率、当前漏服、曾漏服、连续无漏服天数、医生/自己调整次数；
- 趋势图、日历热力图、按药品与时段分布；
- 口径在页面上可解释，任一数字可下钻到具体记录。

### 主题与体验

- 亮色 / 暗色 / 跟随系统（白天亮色、晚上自动暗色）；
- 5 套配色：温润药本（默认）、清风医疗、深夜护航、柔光珊瑚、素简黑白；
- 手机端：底部标签栏、底部弹层、自定义日期/时间/选择器、PWA 可安装；
- 全应用禁止浏览器原生弹窗与原生日期/时间选择器。

## 界面截图

今日页一屏看完当天所有安排，进度、库存、到没到点一眼就清楚：

| 今日页（手机） | 今日页（桌面） | 批量补记（v0.5.0） |
|---|---|---|
| ![今日页](docs/screenshots/demo/02-today.png) | ![桌面今日页](docs/screenshots/demo/20-desktop-today.png) | ![批量补记](docs/screenshots/demo/24-backfill-sheet.png) |

| 药品与库存 | 用药计划 | 依从性统计 |
|---|---|---|
| ![药品](docs/screenshots/demo/08-medicines.png) | ![计划](docs/screenshots/demo/05-plans.png) | ![统计](docs/screenshots/demo/10-stats.png) |

> 截图里的账号与用药数据均为虚构示例，不含任何真实用药信息。完整逐页截图见 [docs/README.md](docs/README.md)。

## 安装与使用（零基础照着做）

### 0. 先搞懂一件事：它是网页服务

**这个程序没有桌面窗口，也不是双击就弹界面的软件。** 它启动后会在你的电脑上开一个「网站」，你用**浏览器**访问就能用。

- 启动时弹出的**黑色命令行窗口就是服务本身**，用的时候别关它——关掉窗口，网站就停了。
- 双击 `medcare.exe` 之所以「没反应」，是因为它是**后台服务**，不带界面；请用下面 Windows 一节的 `启动.bat`，或手动在命令行里启动。
- 第一次打开要**注册**，第一个注册的账号自动成为**管理员（超级管理员）**；家人再各自注册账号、被邀请进同一个「用药本」一起照看。

> ⚠️ **必须知道的一个坑**：本机压缩包里，前端网页放在 `www` 文件夹里，而程序默认在当前目录找网页。
> 所以启动时**一定要带上 `-web-dir ./www`**（Windows 写 `-web-dir .\www`），否则会「能启动、但浏览器打开是 404 白页」。
> 下面每一处命令都替你带好了，照抄即可。

### 1. 选一种安装方式

| 你的情况 | 用哪个方式 | 一句话理由 |
|---|---|---|
| 有一台飞牛 NAS | [飞牛 fnOS](#6-方式五飞牛-fnos应用中心安装包) | 点几下装好，开机自启，手机随时访问 |
| 有 Docker（群晖/威联通/服务器/自己电脑） | [Docker](#5-方式四docker推荐-nas--服务器) | 一条命令，升级方便，数据不丢 |
| Windows 电脑，不想装任何东西 | [Windows](#2-方式一windows) | 解压即用 |
| Mac 电脑 | [macOS](#3-方式二macos) | 解压即用 |
| Linux 服务器 | [Linux](#4-方式三linux) | 解压即用，可配开机自启 |

下载渠道（五种方式都用这里的包）：

| 渠道 | 地址 |
|---|---|
| GitHub Releases（推荐） | <https://github.com/TechFunWay/medcare/releases> —— 各平台压缩包、飞牛 `.fpk`、`docker-compose.yml` |
| Gitee 发行版 | <https://gitee.com/TechFunWay/medcare/releases> —— 国内镜像，产物与 GitHub 一致 |
| Docker 镜像 | `docker pull techfunways/medcare:latest`（amd64 / arm64 多平台） |
| 官网介绍页 | <https://techfunway.wycto.cn/fnapp/medcare> |

**文件名怎么读**：`techfunway-medcare-v0.4.0-windows-amd64.zip`

- `windows` / `macos` / `linux` = 系统（`macos` 就是 macOS）
- `amd64` = Intel/AMD 的 64 位（绝大多数电脑）；`arm64` = ARM 64 位（Apple 芯片 M1/M2/M3/M4、部分 NAS）
- `.zip` 是 Windows 包，`.tar.gz` 是 macOS / Linux 包，`.fpk` 是飞牛安装包
- 文件名里的 `v0.4.0` 只是举例，**以 Releases 页面最新版本号为准**

### 2. 方式一：Windows

1. **下载** `techfunway-medcare-v<版本>-windows-amd64.zip`。
2. **解压**：右键压缩包 → 解压到当前文件夹。**不要在压缩包里直接双击运行**，必须先解压。解压后目录里应该有这两样，**`medcare.exe` 和 `www` 文件夹一个都不能少、不能分开**：

   ```
   techfunway-medcare-v0.4.0-windows-amd64\
   ├── medcare.exe     ← 后端服务（含接口）
   └── www\            ← 前端网页，缺了浏览器只会显示 404
   ```

3. **推荐做法：直接用包内自带的三个脚本**（从 v0.5.2 起 zip 里就有，解决「双击没反应」和「打开 404」两个坑）：
   - 第一次双击 **`setup.bat`**：一路回车（每行括号里就是默认值），它会自动配置并把服务**挂在后台**、顺手打开浏览器；
   - 以后每天双击 **`启动.bat`** 即可（已配置过就直接后台启动并打开浏览器，不用命令行）；
   - 想停掉就双击 **`停止.bat`**。配置存在同目录 `medcare.config.json`，日志在 `data\logs\service.log`。

   老办法（自己写启动脚本）也仍然可用：新建文本文档粘贴下面内容，改名 `我的启动.bat`，双击即可**：

   ```bat
   @echo off
   cd /d "%~dp0"
   start "" http://localhost:8913
   medcare.exe -data-dir .\data -web-dir .\www
   pause
   ```

   四行在干什么：`cd /d "%~dp0"` 切到脚本所在目录；`start` 打开浏览器；第三行启动服务（`-data-dir .\data` 把数据存到 `data` 文件夹，`-web-dir .\www` 指定网页目录）；`pause` 让窗口在出错时不闪退，方便看报错。

4. **或者手动启动**：在解压目录的地址栏输入 `cmd` 回车（在该目录打开命令行），然后输入：

   ```bat
   medcare.exe -data-dir .\data -web-dir .\www
   ```

   > Windows 里要写 `medcare.exe`，**不要写 `./medcare.exe`**（`./` 是 macOS / Linux 的写法，Windows 会提示「不是内部或外部命令」）。
5. **成功的样子**：这个应用默认把日志写进 `data\logs`，黑色窗口里可能看不到字，**这是正常的**；打开浏览器能进就是成功了。想看实时日志，就在命令最后加 `-log-console`，窗口会打印 `medcare 0.4.0`、`Access URL: http://localhost:8913`。
6. **打开使用**：浏览器地址栏输入 <http://localhost:8913>，先点「注册」建管理员账号。
7. **关闭服务**：在那个黑色窗口按 `Ctrl + C`，或直接关掉窗口。
8. **让手机也能访问**：见[常见问题](#9-常见问题)里的「手机怎么访问」。

### 3. 方式二：macOS

1. **先看芯片**：苹果菜单 → 关于本机 → 「芯片」一栏。`Apple M1 / M2 / M3 / M4` 下载 `macos-arm64`；`Intel` 下载 `macos-amd64`。
2. **解压**：双击 `.tar.gz` 自动解压出同名文件夹。
3. **第一次运行会被系统拦住**（应用未签名，属正常现象）：右键点 `medcare` 文件 → 打开 → 再点「打开」；或在「终端」执行一次 `xattr -d com.apple.quarantine ./medcare`。
4. **启动（推荐 setup）**：打开「终端」，`cd` 到解压出来的目录，执行：

   ```bash
   ./setup.sh        # 等价 ./medcare setup：一路回车，默认后台启动并打开浏览器
   ```

   之后管理用 `./start.sh`（可加 `--open`）、`./stop.sh`、`./status.sh`、`./restart.sh`，
   关终端服务也不会停。想前台看日志就用老写法：

   ```bash
   ./medcare -data-dir ./data -web-dir ./www
   ```

   > 偷懒写法：在访达里把文件夹拖进终端窗口，会自动填好路径。
5. **打开使用**：浏览器访问 <http://localhost:8913>。（终端没有字也是正常的，日志在 `data/logs`；想看得更清楚就在命令后加 `-log-console`。）

### 4. 方式三：Linux

1. **看架构**：`uname -m` —— `x86_64` 用 `linux-amd64`，`aarch64` 用 `linux-arm64`。
2. **解压并赋权**：

   ```bash
   tar -xzf techfunway-medcare-v<版本>-linux-amd64.tar.gz
   cd techfunway-medcare-v<版本>-linux-amd64
   chmod +x medcare      # 不写这步会报 Permission denied
   ```

3. **启动**：图省事直接 `./setup.sh`（一路回车，默认后台常驻，关终端不停；`./status.sh` 看地址与 PID）。
   想先前台试跑就用：`./medcare -data-dir ./data -web-dir ./www`，浏览器能打开就说明没问题，`Ctrl + C` 停掉。
4. **后台常驻（两条路选一）**：简单就用包内 `./setup.sh`（上面第 3 步，进程由系统收养、随配置自启到下次重启机器前都活着）；
   要开机自启与崩溃拉起，再配 systemd：新建 `/etc/systemd/system/medcare.service`：

   ```ini
   [Unit]
   Description=MedCare 用药管理
   After=network.target
   
   [Service]
   Type=simple
   WorkingDirectory=/opt/medcare
   ExecStart=/opt/medcare/medcare -data-dir /opt/medcare/data -web-dir /opt/medcare/www
   Restart=always
   RestartSec=3
   User=medcare
   
   [Install]
   WantedBy=multi-user.target
   ```

   ```bash
   sudo systemctl daemon-reload
   sudo systemctl enable --now medcare
   sudo systemctl status medcare      # 看是否 active (running)
   ```

5. **放行端口**：`sudo ufw allow 8913/tcp`（Debian/Ubuntu）或 `sudo firewall-cmd --add-port=8913/tcp --permanent && sudo firewall-cmd --reload`（CentOS/RHEL）。

### 5. 方式四：Docker（推荐 NAS / 服务器）

1. **先装 Docker**：Windows / macOS 装 [Docker Desktop](https://www.docker.com/products/docker-desktop/)，Linux 用 `curl -fsSL https://get.docker.com | sh`。装完等托盘图标变绿，或 `docker info` 能正常输出再继续。
2. **推荐用 compose**：发行目录里带了两份 compose——`docker-compose.v0.8.0.yml` 固定本版本，`docker-compose.latest.yml` 自动跟随 latest。进入该目录 `docker compose -f docker-compose.v0.8.0.yml up -d` 即可；下面这份是等价内容，放进一个空目录也行：

   ```yaml
   services:
     techfunway-medcare:
       image: techfunways/medcare:latest
       container_name: techfunway-medcare
       ports:
         - "8913:8913"             # 左边是本机端口，右边是容器内端口，别改右边
       volumes:
         - ./data:/app/data        # 数据：数据库 / 上传 / 日志都在同级 data 文件夹
       environment:
         - TZ=Asia/Shanghai
         - ENV=release
         - DATA_DIR=/app/data
       command: ["-data-dir", "/app/data", "-web-dir", "./static/dist"]   # 镜像内前端在 static/dist，已替你带好
       restart: unless-stopped
   ```

   ```bash
   docker compose up -d        # 启动
   docker compose logs -f      # 看日志，Ctrl+C 退出查看（不会停服务）
   docker compose down         # 停止（数据在同级 ./data 文件夹里，不会丢）
   docker compose pull && docker compose up -d   # 升级
   ```

   > Docker 镜像里前端放在 `/app/static/dist`，compose 的 `command` 已经写了 `-web-dir ./static/dist`，**不用你操心**；这和本机压缩包放在 `www` 不一样，别搞混。
   >
   > **数据在哪**：默认是 compose 同级的 `./data` 文件夹（首次 `up -d` 会自动创建），里面是数据库、上传的图片和日志。升级、重建容器都别删；彻底清空重装先 `docker compose down`，再手动删除 `./data` 文件夹（`down -v` 不会删这种绑定目录）。
   >
   > **多架构镜像归档**：`docker load -i` 需要 Docker 24+（启用 containerd 镜像存储，Docker Desktop 默认已开启）才能同时载入 amd64 与 arm64；较旧的 Docker 引擎只会导入一个架构，请直接用 Docker Hub 上的多架构镜像（`docker pull techfunways/medcare:v0.8.0`）或使用对应架构的安装包。
   >
   > **从旧命名卷迁移**：v0.7.0 之前默认用命名卷 `medcare-data`（实际名称通常带项目前缀，例如 `medcare_medcare-data`），新版 compose 用 `./data` 绑定，不会自动读取旧卷。要保留旧数据：先停掉旧容器，执行 `docker volume ls | grep medcare` 找到旧卷名，再把旧卷内容复制到 `./data`，例如：
   >
   > ```bash
   > docker run --rm -v <旧卷名>:/from -v "$PWD/data":/to alpine sh -c 'cp -a /from/. /to/'
   > ```
   >
   > 之后正常 `docker compose up -d`。不迁移的话旧卷仍会保留，但新容器会像全新安装一样看不到旧数据。
3. **或者一条命令**：

   ```bash
   docker run -d --name techfunway-medcare \
     -p 8913:8913 \
     -v "$PWD/data:/app/data" \
     -e TZ=Asia/Shanghai -e ENV=release -e DATA_DIR=/app/data \
     --restart unless-stopped \
     techfunways/medcare:latest
   ```

4. **端口被占用**：改冒号**左边**的数字，例如 `-p 18913:8913`，然后访问 `http://localhost:18913`。改右边（容器内端口）会导致打不开，这是最常见的错误。
5. **数据在哪**：就是 compose 文件同级的 `./data` 文件夹（里面是数据库、上传的图片与日志）。**删容器不丢数据，删掉 ./data 才丢。** 用 `docker run -v "$PWD/data:/app/data"` 时则是当前目录下的 `data` 文件夹。

### 6. 方式五：飞牛 fnOS（应用中心安装包）

1. **看 CPU 架构**：飞牛「系统设置 → 关于」里看处理器。Intel / AMD 选 `x86`，ARM 选 `arm64`。
2. **下载** `techfunway-medcare_v<版本>_x86.fpk` 或 `techfunway-medcare_v<版本>_arm64.fpk`。
3. **安装**：飞牛桌面 → 应用中心 → 右上角「手动安装」→ 选择下载的 `.fpk` → 等待完成。
4. **打开**：装好后桌面出现「用药管理」图标，点开即用。走飞牛统一网关，**不用记端口、不用自己输地址**；也可以在局域网浏览器访问 `http://<飞牛IP>:8913` 使用应用自身账号。
5. **登录**：网关入口支持「使用飞牛 NAS 登录」和应用账号密码；直连 `IP:8913` 入口只支持应用账号密码注册登录，不暴露飞牛登录接口。
6. **数据位置**：存在飞牛的应用数据目录（`/vol1/@appdata/techfunway-medcare`），**卸载应用不会删数据**，重装 / 升级都不丢。

### 7. 启动参数逐项说明

用 `medcare.exe -help`（macOS / Linux 用 `./medcare -help`）可以随时看到这张表。

| 参数 | 默认值 | 是干什么的 | 什么时候需要改 |
|---|---|---|---|
| `-host` | 空（自动） | 直连端口监听地址。留空只绑本机 `127.0.0.1` 和本机各网卡的局域网 IPv4，**不监听 IPv6 全地址**（飞牛上架要求） | 一般不用改。只允许本机填 `127.0.0.1`；确实需要公网可达（全部 IPv4+IPv6，有暴露风险）填 `0.0.0.0`；飞牛包在「运行配置 → 监听地址」填 |
| `-port` | `8913` | 服务监听哪个端口，就是浏览器地址里 `:` 后面那个数字 | 端口被别的软件占用时改，例如 `-port 18913`，然后访问 `http://localhost:18913` |
| `-data-dir` | `./data` | **所有数据都放这个文件夹**：数据库、上传的图片、日志 | 想把数据放到别的盘（如 NAS 存储空间、D 盘）时改 |
| `-web-dir` | `./`（当前目录） | 前端网页所在目录。程序会到这里找 `index.html` | **本机压缩包请显式写 `-web-dir ./www`**，否则打开 404；Docker 镜像内是 `-web-dir ./static/dist`（compose 已带，不用管） |
| `-upload-dir` | `<数据目录>/uploads` | 单独指定上传文件的存放位置 | 想把附件和数据库分开放（如附件放大容量盘）时改 |
| `-logmode` | `release` | 日志详细程度；`debug` 会打印每个请求 | 排查问题时临时改成 `debug`，平时别动 |
| `-rate-limit` | `20` | 未登录接口每分钟最多请求几次，防刷 | 内网自用嫌慢可以设 `0`（不限） |
| `-cors-origin` | `*` | 允许哪些网址跨域调用接口 | 只在做二次开发、前后端分离部署时需要改 |
| `-log-retention-days` | `30` | 日志保留几天，超期自动删 | 想留更久就改大；`0` = 永久保留 |
| `-log-console` | 关（`false`） | 日志是否同时打印到命令行窗口。默认只写文件 | 想在窗口里看启动信息和实时日志就加 `-log-console` |
| `-device-type` | 空 | 只用于匿名统计里的「部署形态」标签 | 一般不用管 |
| `-disable-stats` | 关 | 关闭匿名使用统计上报 | 不想上报任何数据时加这个开关 |
| `-fnos-app` | 关 | 以飞牛统一网关模式运行（走 Unix Socket） | **只在飞牛上由安装包自动加**，手动部署不要用 |
| `-gateway-socket` | 空 | 飞牛网关 Socket 路径（配合 `-fnos-app`） | 同上，飞牛安装包自动填 |
| `-gateway-prefix` | `/app/techfunway-medcare` | 飞牛网关路径前缀（配合 `-fnos-app`） | 同上，一般不改 |
| `-gateway-web-dir` | 空 | 飞牛网关前缀版前端目录（配合 `-fnos-app`） | 飞牛安装包自动设置为 `ui/`，直连版前端放在 `www/` |
| `-reset-admin-password` | — | 忘记管理员密码时，把第一个管理员密码**重置为随机强密码并打印在终端**后退出 | 忘记密码时用，**用完记得登录改密码** |
| `-admin-password` | 空 | 配合 `-reset-admin-password` 使用：直接指定重置后的新密码（至少 6 位）；留空则随机生成 | 想自己定重置后的密码时用 |
| `-version` | — | 打印版本号后退出 | 想知道装的是哪个版本 |
| `-help` / `-h` | — | 打印全部参数说明后退出 | 忘了参数怎么写 |

**环境变量对照表**：同名环境变量优先级**高于**命令行参数（Docker 里就是靠它传参）。

| 环境变量 | 对应参数 | 说明 |
|---|---|---|
| `HOST` | `-host` | 监听地址 |
| `PORT` | `-port` | 监听端口 |
| `DATA_DIR` | `-data-dir` | 数据目录 |
| `DB_PATH` | 无 | 直接指定数据库文件路径（默认 `<数据目录>/db/medcare.db`） |
| `WEB_DIR` | `-web-dir` | 前端目录 |
| `ENV` | `-logmode` | `release` / `debug` |
| `RATE_LIMIT` | `-rate-limit` | 未登录接口限流 |
| `CORS_ORIGIN` | `-cors-origin` | 允许的跨域来源 |
| `LOG_RETENTION_DAYS` | `-log-retention-days` | 日志保留天数 |
| `LOG_CONSOLE` | `-log-console` | `true` / `false` |
| `DEVICE_TYPE` | `-device-type` | 部署形态标签 |
| `DISABLE_STATS` | `-disable-stats` | 设 `1` 或 `true` 关闭统计上报 |
| `ADMIN_PASSWORD` | `-admin-password` | 配合重置密码时指定新密码 |

**免参数子命令（v0.5.2 起）**——不想记上面这些参数就用它们：

| 命令 | 做什么 |
|---|---|
| `medcare setup` | 交互式向导：监听地址、端口、数据目录、前端目录、上传目录、日志模式逐项问（**直接回车就是默认值**），问完默认**后台启动**，Windows/macOS 还会顺手打开浏览器；配置存进 `medcare.config.json` |
| `medcare start` | 按保存的配置后台启动（加 `--open` 同时打开浏览器） |
| `medcare stop` | 停止后台服务 |
| `medcare restart` | 重启后台服务 |
| `medcare status` | 打印访问地址、运行状态、PID 与日志路径 |

> setup 只管本机双击/命令行用户；Docker、飞牛安装包的启动方式不变，
> 原有 `medcare -port ... -data-dir ...` 前台启动也照常可用。

**常用组合示例**（每条都写明做了什么）：

```bat
:: Windows：换成 18913 端口，数据放 D 盘（避开系统盘）
medcare.exe -port 18913 -data-dir D:\medcare-data -web-dir .\www
```

```bash
# macOS / Linux：换端口 + 在终端看实时日志（排查问题时用）
./medcare -port 18913 -data-dir ./data -web-dir ./www -log-console

# 只想知道版本
./medcare -version
```

### 8. 数据存在哪、怎么备份、怎么升级

数据全部在 `-data-dir` 指定的目录里（默认 `./data`）：

```
data/
├── db/medcare.db     ← 数据库（账号、用药本、药品、库存、计划、打卡、统计全在这）
├── uploads/          ← 上传的图片（处方、药盒、缴费单照片等）
├── logs/             ← 运行日志
└── backups/          ← 应用内「备份」生成的快照
```

- **备份**：停服务后把整个 `data` 目录复制走即可；也可以在应用内「系统管理 → 备份」点一下生成快照，或把备份下载到本地（`.db` 文件）。
- **恢复**：应用内「系统管理 → 备份 → 恢复」可以从**本地上传**一个 `.db` 备份文件恢复，恢复前会自动做一次安全快照，失败不会改动现有数据。换电脑迁移就用这个。
- **升级**：替换掉 `medcare` 二进制与 `www` 目录（Docker 用 `docker compose pull && up -d`），**`data` 目录一个字都不要动**，重启后自动迁移数据库结构，数据不会丢。

### 9. 常见问题

**① 双击 `medcare.exe` 没反应 / 窗口一闪就没了**
→ 它是后台服务，不是桌面软件，双击不带界面。请用 `启动.bat` 启动；想看报错就在该目录开命令行运行 `medcare.exe`，窗口会停住并打印错误。

**② 能启动，但浏览器打开显示 `404 page not found`（最常见）**
→ 几乎都是**没带 `-web-dir ./www`**：发行包把网页放在 `www` 文件夹里，而程序默认在当前目录找，找不到就全是 404。把命令补上 `-web-dir ./www`（Windows 为 `-web-dir .\www`）重启即可；并确认 `www` 文件夹和 `medcare.exe` 在同一级目录。

**③ 提示端口被占用（`address already in use` / `bind: address already in use`）**
→ 8913 被别的程序占了。换一个端口启动：`medcare.exe -port 18913`，然后访问 `http://localhost:18913`。

**④ 忘记管理员密码**
→ 在数据目录所在机器上执行 `medcare -data-dir ./data -reset-admin-password`，会把管理员密码重置为随机强密码并打印在终端；想自己定就加 `-admin-password 你的新密码`。详见 [重置管理员密码](#重置管理员密码忘记密码时)。

**⑤ 手机怎么访问**
→ 手机和电脑连**同一个 WiFi**，在手机浏览器打开 `http://<电脑的局域网IP>:8913`，例如 `http://192.168.1.10:8913`。查本机 IP：Windows 命令行输入 `ipconfig`，找「IPv4 地址」；macOS / Linux 用 `ifconfig` 或 `ip addr`。

**⑥ Windows 防火墙拦住 / 手机打不开**
→ 第一次启动时如果弹出「是否允许访问网络」，一定要点**允许**。已经点了拒绝的话，去「Windows 安全中心 → 防火墙和网络保护 → 允许应用通过防火墙」里把 `medcare.exe` 勾上（专用网络即可）。

**⑦ 升级会不会丢数据**
→ 不会，只要不动 `data` 目录。升级只替换程序与前端文件。


## 技术架构

| 层 | 技术 |
|---|---|
| 后端 | Go + Gin + GORM + SQLite（WAL，单连接） |
| 调度 | 通知派发（每分钟）、每日总结、日终漏服结算（00:10）、库存对账（03:30） |
| 实时 | SSE 推送 + 修订号轮询兜底 |
| 前端 | Vue 3 + TypeScript + Vite + Pinia + Vue Router |
| 公共能力 | smallgo：认证、用户权限、系统配置、备份、审计、匿名统计 |

业务代码集中在 `server/medcare/`；数据边界是 `book_id`，非成员一律 404。

## 用户管理与注册审核

管理员在「我的 → 用户管理」里可以新增用户、改用户名、改角色（管理员/普通用户）、
启用或禁用账号、重置密码、删除账号（不能删除或禁用自己，也不能取消自己的管理员身份）。

**超级管理员**：首次注册的那个账号就是超级管理员。它的设置任何账号都不能改——不能改名、
改角色、禁用、删除或重置密码，包括它自己；忘记密码只能用下面的命令行重置。普通用户可以被
提升为管理员，但普通管理员同样动不了超级管理员。

「偏好设置 → 管理员配置 → 注册审核」可打开「普通用户注册需审核」：打开后新注册的普通账号
处于「待审核」，登录会提示等待审核，管理员在用户管理里点「通过审核，允许登录」后才能使用；
首个注册的管理员不受影响。

## 重置管理员密码（忘记密码时）

不需要登录网页，在服务器上执行一次命令即可。**建议先停掉正在运行的服务**（避免和运行中的
进程同时写 SQLite），重置完再启动。

命令格式：

```sh
medcare -data-dir <该实例的数据目录> -reset-admin-password [-admin-password '新密码']
```

- 不加 `-admin-password`：随机生成一个强密码并**打印在终端**，照着复制即可；
- 加 `-admin-password '新密码'`：直接指定（至少 6 位）；
- 只重置**第一个管理员账号**的密码，并让该账号已签发的登录令牌全部失效；其它数据一律不动。

### 本机日常实例（`~/develop/apps/medcare`）

```sh
cd ~/develop/apps/medcare
./stop.sh
./bin/medcare -data-dir ./data -reset-admin-password
# 指定密码就加：-admin-password '你的新密码'
./start.sh
```

### 飞牛 NAS（fpk 安装）

先在应用中心把「用药管理」停掉，再在该应用安装目录执行（路径以应用中心显示为准，
一般在 `/vol1/@appstore/` 或 `/vol1/@appdata/` 下；`-data-dir` 指向这个应用自己的数据目录）：

```sh
cd /vol1/@appstore/techfunway-medcare          # 换成实际安装目录
./medcare -data-dir /vol1/@appdata/techfunway-medcare -reset-admin-password
```

执行完回应用中心启动应用，用新密码登录。路径不确定时看应用详情里的「安装位置 / 数据目录」。

### Docker

```sh
docker exec -it <容器名> /app/medcare -data-dir /data -reset-admin-password
# 或停容器后一次性执行：
# docker run --rm -v <数据卷>:/data <镜像> -data-dir /data -reset-admin-password
```

### 裸二进制

```sh
./medcare -data-dir ./data -reset-admin-password
```

## 本地开发

```sh
cd server && go run .            # 后端，默认 8913
cd web && npm run dev            # 前端，:3000 代理 /api 到 :8913
make build                       # 前端 → server/static/dist，再编译后端
bash scripts/smoke.sh            # 端到端冒烟（临时端口 + 临时数据目录）
bash scripts/build-fnpack-local.sh both   # 一次产出 x86 + arm64 两个飞牛包
```

## 设计文档

1. [需求规格说明书](docs/01-requirements-spec.md) — 做什么、角色权限、P0/P1、验收。
2. [概要设计](docs/02-high-level-design.md) — 用药本上下文、模块、关键流程、部署。
3. [详细设计](docs/03-detailed-design.md) — 表结构、API、算法、AI、通知、安全、测试。
4. [UI/UX 交互分册](docs/04-ui-ux-spec.md) — 视觉、组件、页面、交互、移动端验收。
5. [UI 方案样稿](design/README.md) — 5 套风格静态样稿与选择说明。
6. [文档索引](docs/README.md) — 阅读顺序与界面预览。

## 关键约定

- **端口** 8913；`config.go`、`app.json`、`fnpack/manifest`、向导、Docker 必须一致。
- **包名** techfunway-medcare；网关前缀 `/app/techfunway-medcare`；数据目录同名。
- **飞牛入口** `type: url` 新页面打开，`protocol: ""` + 网关字段。
- **时区** 固定北京时间，前端格式化不受设备时区影响；存储与比较统一 UTC。
- **数据边界** 所有业务数据带 `book_id`，先校验成员身份。
- **禁止原生弹窗** `alert/confirm/prompt` 一律不用，日期/时间/下拉也自定义。
- **手机端** 375×667 无横向滚动；输入 16px；触控 44px；无重模糊动画。
- **安全** 通知/AI/SMTP 密钥 AES-GCM 加密；邀请 token 只存哈希；处方图私有。

## 更新日志

见 [CHANGELOG.md](CHANGELOG.md)。

## 免责声明

本应用只帮助记录和提醒，不提供诊断、用药建议或剂量推荐。请遵医嘱。