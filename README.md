# tete-manager-notifier

为 Teslamate 自建用户打造的轻量级伴侣服务：通过监听车辆 MQTT 状态并结合 Teslamate 数据库，提供：

1. **特特管家推送通知**：在行程结束、充电开始、充电结束时，自动推送格式化通知到「特特管家」iOS App。
2. **实时遥测仪表盘服务**（v1.1.0 新增，默认关闭）：提供带 Bearer Token 鉴权的 HTTP 快照与 WebSocket 实时推送接口，支持行驶中实时能耗/功率/趋势曲线、充电状态及发车前上次行程回显，可直接接入 RyPlay CarPlay 仪表盘或其他第三方前端。

## 效果展示

### 实时遥测仪表盘（接入示例：RyPlay CarPlay 仪表盘）

#### 上下停靠布局 · 夜间主题
![上下停靠实时仪表盘（夜间主题）](./images/dashboard-bottom-dark.png)

#### 左右侧栏布局 · 日间主题
<img src="./images/dashboard-side-light.png" width="280" alt="左右侧栏实时仪表盘（日间主题）" />

### 特特管家推送通知

#### 通知截图 1
![通知截图1](./images/notification1.jpg)

#### 通知截图 2
![通知截图2](./images/notification2.jpg)

## 功能特性

- 行程结束、充电开始/结束自动推送通知，支持防抖与退避重试
- 内置实时遥测聚合器：基于 MQTT 实时状态 + Teslamate 数据库行程锚点，计算实时/平均能耗、能量回收率、电费估算、续航达成率、预估可达里程、速度/功率趋势曲线与四轮胎压
- 支持发车前待机展示最近一次已完成行程与最近充电记录，充电中实时推送充电功率曲线与剩余时间
- 直接集成到现有 Teslamate `docker-compose` 环境，资源占用低
- 多架构 Docker 镜像支持（`linux/amd64`、`linux/arm64`）

---

## Docker 部署

### 前提条件

- 已运行 Teslamate（包含 `database` 和 `mosquitto` 服务）
- 基于 Teslamate v3.0.0 开发，其他版本车友已验证可用
- 已安装 Docker 与 Docker Compose

### 1. 编辑 `docker-compose.yml`

在现有 Teslamate 的 `docker-compose.yml` 的 `services` 中添加以下服务（可参考 [docker-compose.yml.example](./docker-compose.yml.example)）：

```yaml
services:
  # ... 现有的 Teslamate 服务 ...

  tete-notifier-1:
    image: wenryon/tete-notifier:latest
    restart: always
    environment:
      - API_TOKEN= # 特特管家的完整推送 API 地址（留空或删掉此行即关闭推送通知，仅运行仪表盘）
      - DATABASE_HOST=database # 对应数据库服务名
      - DATABASE_USER=teslamate
      - DATABASE_PASS= # 数据库密码
      - DATABASE_NAME=teslamate
      - MQTT_HOST=mosquitto # 对应 MQTT 服务名
      - CAR_ID=1 # 车辆 ID，默认 1
      - PUSH_DEBOUNCE_SECONDS=5 # 推送防抖动初始时间（秒），默认 5

      # === 以下为实时遥测仪表盘配置（按需开启） ===
      - TELEMETRY_ENABLED=true
      - TELEMETRY_LISTEN_ADDR=:8080
      - TELEMETRY_TOKEN=请替换为32位以上高强度随机密钥
      - TELEMETRY_PUSH_INTERVAL_MS=250
      - TELEMETRY_UNIT_PRICE=0 # 可选：自定义电价（元/kWh）；0 表示自动取上次充电平均单价
    ports:
      - "127.0.0.1:8080:8080" # 建议仅监听本机回环，通过反向代理对外提供 HTTPS/WSS
    depends_on:
      - database
      - mosquitto

  # 如有多辆车，可新增容器并修改 CAR_ID 与映射端口（车友已验证可行）
```

> **按需组合使用**：
> - **仅用通知（与 `v1.0.x` 一致）**：填写 `API_TOKEN`，不设置 `TELEMETRY_ENABLED`（或设为 `false`），服务不会监听 HTTP 端口。
> - **仅用仪表盘（不接特特管家通知）**：**留空或删除 `API_TOKEN`**，将 `TELEMETRY_ENABLED=true` 并设置 `TELEMETRY_TOKEN` 即可；程序会自动关闭全部推送通知，不会发起任何外部推送请求或报错，同时仍保留充电结束后的电价与充电结算自动刷新。

#### 纯仪表盘模式最简配置示例（不接入特特管家通知）

```yaml
services:
  tete-notifier-1:
    image: wenryon/tete-notifier:latest
    restart: always
    environment:
      - DATABASE_HOST=database
      - DATABASE_USER=teslamate
      - DATABASE_PASS= # 数据库密码
      - DATABASE_NAME=teslamate
      - MQTT_HOST=mosquitto
      - CAR_ID=1
      - TELEMETRY_ENABLED=true
      - TELEMETRY_LISTEN_ADDR=:8080
      - TELEMETRY_TOKEN=请替换为32位以上高强度随机密钥
      - TELEMETRY_PUSH_INTERVAL_MS=250
      - TELEMETRY_UNIT_PRICE=0
    ports:
      - "127.0.0.1:8080:8080"
    depends_on:
      - database
      - mosquitto
```

### 2. 环境变量说明

#### 基础通知与连接配置

| 环境变量 | 类型 | 说明 | 必填 | 默认值 |
| --- | --- | --- | --- | --- |
| `API_TOKEN` | string | 「特特管家」iOS App 提供的完整推送 API 地址（**留空即关闭通知推送，进入纯仪表盘模式**） | 条件必填 | 空 |
| `DATABASE_HOST` | string | Teslamate PostgreSQL 主机名或容器服务名 | 否 | `database` |
| `DATABASE_PORT` | int | PostgreSQL 端口 | 否 | `5432` |
| `DATABASE_USER` | string | 数据库用户名 | 否 | `teslamate` |
| `DATABASE_PASS` | string | 数据库密码 | 是 | - |
| `DATABASE_NAME` | string | 数据库名称 | 否 | `teslamate` |
| `MQTT_HOST` | string | Teslamate MQTT（Mosquitto）主机名或容器服务名 | 否 | `mosquitto` |
| `MQTT_PORT` | int | MQTT 端口 | 否 | `1883` |
| `MQTT_USER` | string | MQTT 用户名（未开启鉴权留空） | 否 | 空 |
| `MQTT_PASS` | string | MQTT 密码（未开启鉴权留空） | 否 | 空 |
| `CAR_ID` | int | Teslamate 车辆 ID | 否 | `1` |
| `LOG_LEVEL` | string | 日志级别（`debug` / `info` / `warn`） | 否 | `info` |
| `PUSH_DEBOUNCE_SECONDS` | int | 行程/充电结束推送防抖初始秒数（后续按指数退避最多重试 3 次） | 否 | `5` |

#### 实时遥测仪表盘配置

| 环境变量 | 类型 | 说明 | 必填 | 默认值 |
| --- | --- | --- | --- | --- |
| `TELEMETRY_ENABLED` | bool | 是否启用实时遥测 HTTP/WS 服务（`true`/`1`/`yes`/`on` 开启） | 否 | `false` |
| `TELEMETRY_LISTEN_ADDR` | string | 容器内 HTTP/WS 监听地址 | 否 | `:8080` |
| `TELEMETRY_TOKEN` | string | 接口 Bearer Token 鉴权密钥（建议使用 32 位以上随机字符串） | 开启后必填 | 空 |
| `TELEMETRY_PUSH_INTERVAL_MS` | int | WebSocket 推送最小节流间隔（毫秒），有效范围 `100` ~ `5000` | 否 | `250` |
| `TELEMETRY_UNIT_PRICE` | float | 自定义电费单价（元/kWh）；`<= 0` 时自动读取最近一次充电平均单价 | 否 | `0` |

### 3. 启动与更新服务

> 为避免误升级 Teslamate 主服务或数据库，更新时请始终指定单个服务名并加上 `--no-deps`。

```bash
# 首次启动新增服务
docker compose up -d --no-deps tete-notifier-1

# 拉取并更新到最新镜像（不影响 database / mosquitto / teslamate）
docker compose pull tete-notifier-1
docker compose up -d --no-deps tete-notifier-1

# 查看实时日志
docker compose logs -f tete-notifier-1
```

### 4. 获取 `API_TOKEN`

1. 打开「特特管家」iOS App，在推送配置中获取完整的推送 API 地址。
2. 将该地址填入 `API_TOKEN` 环境变量。

---

## 仪表盘用法与反向代理配置

### 1. 开启服务与配置反向代理（推荐 HTTPS + WSS）

公网访问建议通过 Nginx / 1Panel / Caddy 等反向代理提供 HTTPS 与 WSS，**切勿直接把未加密端口暴露到公网**。

Nginx 反向代理参考配置（需启用 WebSocket 升级头并调大读超时）：

```nginx
server {
    listen 443 ssl http2;
    server_name telemetry.example.com;

    ssl_certificate     /path/to/fullchain.pem;
    ssl_certificate_key /path/to/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # WebSocket 必需配置
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 120s;
        proxy_send_timeout 120s;
    }
}
```

### 2. 验证服务是否可用

```bash
# 1) 健康检查（无需鉴权）
curl -sS https://telemetry.example.com/healthz
# 预期返回：{"status":"ok"}

# 2) 拉取一次完整遥测快照（需携带 Bearer Token）
curl -sS -H "Authorization: Bearer <你的TELEMETRY_TOKEN>" \
  https://telemetry.example.com/api/v1/telemetry/snapshot
```

### 3. 客户端接入说明（如 RyPlay CarPlay 仪表盘）

在客户端配置中填入：

- **服务地址（Base URL）**：`https://telemetry.example.com`（末尾不带斜杠）
- **访问密钥（Token）**：与环境变量 `TELEMETRY_TOKEN` 一致

客户端典型工作流：

1. 启动或进入页面时调用 `GET /api/v1/telemetry/snapshot` 获取首屏快照（也可用此接口做连通性测试）。
2. 建立 `WSS /api/v1/telemetry/ws` 长连接；服务端在建连后会立即推送一帧完整快照，之后在数据变化时按 `TELEMETRY_PUSH_INTERVAL_MS` 节流推送，行驶中额外保证每秒推送一次（使行程时长平滑跳动）。
3. 车辆不同状态下的数据展示策略：
   - **行驶中（`trip.active == true`）**：实时展示当前车速、功率、瞬时/平均能耗、耗电/回收、续航达成率、预估可达里程及速度/功率趋势曲线。
   - **充电中（`charging.active == true`）**：实时展示充电功率、电压/电流/相数、已充入电量、电量/续航进度、剩余充满时间及充电功率曲线。
   - **驻车/发车前（`trip.active == false`）**：服务启动时自动从数据库加载最近一次已完成行程与最近一次充电记录，客户端可直接回显上次行程或充电概要，避免发车前空白。

---

## 实时遥测接口文档（Protocol v1）

### 通用约定

- **协议版本**：响应体固定携带 `"protocol_version": 1`。
- **鉴权方式**：除 `/healthz` 外，所有接口均要求在 HTTP 请求头中携带：
  ```http
  Authorization: Bearer <TELEMETRY_TOKEN>
  ```
  服务端使用恒定时间比对（Constant-Time Compare）校验 Token，不支持在 URL Query 中传递密钥。
- **编码与时间戳**：所有 JSON 响应均为 `UTF-8`；所有 `*_ms` 字段均为 13 位 Unix 毫秒时间戳。
- **空值与省略规则**：部分指标在尚未收到 MQTT 报文或不满足计算门槛（例如低速时的瞬时能耗）时返回 `null` 或按 `omitempty` 省略，客户端应对可选字段做空值容错。

### 状态码汇总

| HTTP 状态码 | 场景 | 响应示例 |
| --- | --- | --- |
| `200 OK` | `/healthz` 或 `/api/v1/telemetry/snapshot` 成功 | JSON 响应体 |
| `101 Switching Protocols` | `/api/v1/telemetry/ws` 升级 WebSocket 成功 | 切换为文本帧推送 |
| `401 Unauthorized` | 缺少 `Authorization: Bearer ...` 或 Token 不匹配 | `{"error":"unauthorized"}` |
| `405 Method Not Allowed` | 使用了非 `GET` 请求方法 | `method not allowed` |
| `500 Internal Server Error` | 服务端内部序列化异常 | `internal error` |

---

### 接口 1：健康检查

- **路径**：`GET /healthz`
- **鉴权**：不需要
- **请求参数**：无
- **响应头**：`Content-Type: application/json; charset=utf-8`
- **响应示例**：

```json
{
  "status": "ok"
}
```

---

### 接口 2：获取实时遥测快照

- **路径**：`GET /api/v1/telemetry/snapshot`
- **鉴权**：必填（`Authorization: Bearer <TELEMETRY_TOKEN>`）
- **请求参数**：无
- **响应头**：
  - `Content-Type: application/json; charset=utf-8`
  - `Cache-Control: no-store`
- **请求示例**：

```bash
curl -i -H "Authorization: Bearer YOUR_TOKEN" \
  https://telemetry.example.com/api/v1/telemetry/snapshot
```

- **响应示例（行驶中）**：

```json
{
  "protocol_version": 1,
  "car_id": 1,
  "car_name": "Model 3",
  "state": "driving",
  "updated_at_ms": 1766365692000,
  "rated_consumption_wh_km": 134.5,
  "unit_price": 0.72,
  "realtime": {
    "speed_kmh": 68,
    "power_kw": 14,
    "instant_consumption_wh_km": 205.9,
    "heading_deg": 182,
    "shift_state": "D",
    "battery_level": 72,
    "usable_battery_level": 71,
    "ideal_range_km": 312.4,
    "rated_range_km": 312.4,
    "est_range_km": 298.6,
    "odometer_km": 24567.8,
    "inside_temp_c": 22.5,
    "outside_temp_c": 11.0,
    "charging_state": "Disconnected",
    "locked": true,
    "is_user_present": true
  },
  "trip": {
    "active": true,
    "drive_id": 1024,
    "started_at_ms": 1766364900000,
    "duration_sec": 792,
    "distance_km": 12.64,
    "start_odometer_km": 24555.16,
    "start_battery_level": 75,
    "end_battery_level": 71,
    "battery_delta_pct": -4,
    "start_range_km": 325.0,
    "end_range_km": 312.4,
    "range_delta_km": -12.6,
    "avg_speed_kmh": 57.5,
    "max_speed_kmh": 89,
    "used_kwh": 2.18,
    "recovered_kwh": 0.41,
    "net_kwh": 1.77,
    "recovery_rate_pct": 18.8,
    "avg_consumption_wh_km": 134.1,
    "estimated_cost": 1.22,
    "range_efficiency_pct": 100.3,
    "actual_reachable_km": 313.3,
    "speed_series": [0, 28.5, 52.0, 68.0],
    "power_series": [0, 34.0, -12.0, 14.0]
  },
  "charging": {
    "active": false,
    "charge_id": 218,
    "started_at_ms": 1766320000000,
    "ended_at_ms": 1766330800000,
    "duration_sec": 10800,
    "is_fast_charger": false,
    "energy_added_kwh": 28.45,
    "energy_used_kwh": 30.12,
    "start_battery_level": 35,
    "end_battery_level": 80,
    "charge_limit_soc": 80,
    "start_range_km": 152.0,
    "end_range_km": 348.0,
    "charge_unit_price": 0.68,
    "estimated_cost": 20.48,
    "power_series": [7.1, 7.2, 7.2, 6.8, 3.2]
  },
  "tpms": {
    "fl": 2.85,
    "fr": 2.85,
    "rl": 2.9,
    "rr": 2.9,
    "updated_at_ms": 1766365690000
  }
}
```

- **响应示例片段（直流快充中 `charging`）**：

```json
{
  "active": true,
  "charge_id": 219,
  "started_at_ms": 1766370000000,
  "duration_sec": 620,
  "is_fast_charger": true,
  "fast_charger_type": "GBT",
  "charger_power_kw": 91,
  "battery_power_kw": 83,
  "charge_efficiency_pct": 91.2,
  "charger_voltage_v": 2,
  "charger_current_a": 0,
  "energy_added_kwh": 10.64,
  "energy_used_kwh": 11.42,
  "start_battery_level": 12,
  "end_battery_level": 29,
  "charge_limit_soc": 90,
  "start_range_km": 51.6,
  "end_range_km": 130.2,
  "time_to_full_min": 30,
  "est_time_to_full_min": 42,
  "charge_unit_price": 0.55,
  "estimated_cost": 6.28,
  "power_series": [40.2, 85.4, 91.0]
}
```

---

### 接口 3：WebSocket 实时推送

- **路径**：`GET /api/v1/telemetry/ws`（客户端使用 `wss://` 或 `ws://` 发起升级握手）
- **鉴权**：在握手 HTTP 请求头携带 `Authorization: Bearer <TELEMETRY_TOKEN>`
- **请求参数**：无
- **推送机制**：
  - **首帧立即推送**：连接建立成功后，服务端立刻发送 1 条完整 `Snapshot` 文本消息（JSON 结构与 `/api/v1/telemetry/snapshot` 完全一致）。
  - **事件节流推送**：车辆 MQTT 数据更新时，按 `TELEMETRY_PUSH_INTERVAL_MS`（默认 250ms）合并节流广播，避免高频刷屏。
  - **行驶/充电中秒级保活更新**：当 `trip.active == true` 或 `charging.active == true` 时，即使期间无新 MQTT 消息，每秒也会主动推送一次快照以更新 `duration_sec` 与实时积分。
  - **心跳保活**：服务端每 `25s` 发送一次 WebSocket `Ping` 控制帧，客户端需在 `60s` 内回复 `Pong`（标准 WebSocket 客户端会自动回复），超时则服务端关闭连接。
  - **背压丢旧保新**：每个连接维护容量为 4 的发送缓冲；网络拥塞时自动丢弃旧帧，始终保证客户端收到最新状态。
- **客户端上行消息**：无需发送业务消息（服务端单向推送，仅消费控制帧与 `Pong`，单帧读上限 `4096` 字节）。

---

### 响应数据字典

#### 1. 顶层对象 `Snapshot`

| 字段 | 类型 | 单位 | 可空/省略 | 说明 |
| --- | --- | --- | --- | --- |
| `protocol_version` | int | - | 必填 | 协议版本号，当前固定为 `1` |
| `car_id` | int | - | 必填 | Teslamate 车辆 ID |
| `car_name` | string | - | 必填 | 车辆显示名称（来自 MQTT `display_name`，未收到前为 `我的 Tesla`） |
| `state` | string | - | 必填 | Teslamate 车辆状态（如 `driving`、`charging`、`online`、`asleep`、`suspended`、`offline`） |
| `updated_at_ms` | int64 | ms | 必填 | 最近一次遥测数据更新的 Unix 毫秒时间戳 |
| `rated_consumption_wh_km` | number | Wh/km | 省略 | 车型额定/基准能耗（来自 Teslamate `cars.efficiency`） |
| `unit_price` | number | 元/kWh | 省略 | 当前生效电价（优先 `TELEMETRY_UNIT_PRICE`，否则取上次充电平均单价） |
| `realtime` | object | - | 必填 | 车辆当前瞬时遥测状态（详见 `RealtimeData`） |
| `trip` | object | - | 必填 | 当前进行中或最近一次已完成行程数据（详见 `TripData`） |
| `charging` | object | - | 省略 | 当前进行中或最近一次已完成充电数据，无任何记录时省略（详见 `ChargingData`） |
| `tpms` | object | - | 必填 | 四轮胎压数据（详见 `TPMSData`） |

#### 2. `realtime`（`RealtimeData`）

| 字段 | 类型 | 单位 | 可空/省略 | 说明 |
| --- | --- | --- | --- | --- |
| `speed_kmh` | number \| null | km/h | 可空 | 当前车速 |
| `power_kw` | number \| null | kW | 可空 | 当前电机功率（正值为输出耗电，负值为动能回收） |
| `instant_consumption_wh_km` | number | Wh/km | 省略 | 瞬时能耗；仅当 `speed_kmh >= 5` 时计算：`power_kw * 1000 / speed_kmh`（保留 1 位小数） |
| `heading_deg` | number \| null | 度（°） | 可空 | 车头航向角（0~359，0 为正北，90 为正东） |
| `shift_state` | string | - | 必填 | 当前档位（如 `D`、`R`、`N`、`P` 或空字符串） |
| `battery_level` | number \| null | % | 可空 | 表显电池电量百分比 |
| `usable_battery_level` | number \| null | % | 可空 | 可用电池电量百分比（剔除低温冻结部分） |
| `ideal_range_km` | number \| null | km | 可空 | 表显理想续航 |
| `rated_range_km` | number \| null | km | 可空 | 表显额定续航 |
| `est_range_km` | number \| null | km | 可空 | 估算续航 |
| `odometer_km` | number \| null | km | 可空 | 车辆总里程 |
| `inside_temp_c` | number \| null | °C | 可空 | 车内温度 |
| `outside_temp_c` | number \| null | °C | 可空 | 车外温度 |
| `charging_state` | string | - | 必填 | 充电状态（如 `Charging`、`Complete`、`Disconnected`、`Stopped`） |
| `locked` | bool \| null | - | 可空 | 车门是否上锁 |
| `is_user_present` | bool \| null | - | 可空 | 驾驶员是否在车内 |

#### 3. `trip`（`TripData`）

> 若无进行中行程且数据库无历史已完成行程，`trip` 仅返回零值基础字段（`active: false, duration_sec: 0, distance_km: 0` 等）。

| 字段 | 类型 | 单位 | 可空/省略 | 说明 |
| --- | --- | --- | --- | --- |
| `active` | bool | - | 必填 | 是否正在行驶中；`false` 且 `started_at_ms > 0` 表示最近一次已完成行程 |
| `drive_id` | uint | - | 省略 | Teslamate 数据库 `drives.id` |
| `started_at_ms` | int64 | ms | 省略 | 行程开始时间戳 |
| `ended_at_ms` | int64 | ms | 省略 | 行程结束时间戳（仅已结束行程存在） |
| `duration_sec` | int64 | s | 必填 | 行程持续时长（行驶中实时递增，已结束为总时长） |
| `distance_km` | number | km | 必填 | 行驶里程（保留 2 位小数） |
| `start_odometer_km` | number | km | 省略 | 起始总里程 |
| `start_battery_level` | number | % | 省略 | 起始电量（优先 `usable_battery_level`，否则 `battery_level`） |
| `end_battery_level` | number | % | 省略 | 当前/结束电量 |
| `battery_delta_pct` | number | % | 省略 | 电量变化（`end - start`，通常为负数，保留 1 位小数） |
| `start_range_km` | number | km | 省略 | 起始续航（优先 `ideal_range_km`，否则 `rated_range_km`） |
| `end_range_km` | number | km | 省略 | 当前/结束续航 |
| `range_delta_km` | number | km | 省略 | 续航变化（`end - start`，通常为负数，保留 1 位小数） |
| `avg_speed_kmh` | number | km/h | 必填 | 平均车速（`distance_km / (duration_sec / 3600)`，保留 1 位小数） |
| `max_speed_kmh` | number | km/h | 必填 | 本段行程最高车速（保留 1 位小数） |
| `used_kwh` | number | kWh | 必填 | 累计驱动耗电量（正功率按时间积分，保留 3 位小数） |
| `recovered_kwh` | number | kWh | 必填 | 累计动能回收电量（负功率按时间积分，保留 3 位小数） |
| `net_kwh` | number | kWh | 必填 | 净耗电量（`max(0, used_kwh - recovered_kwh)`，保留 3 位小数） |
| `recovery_rate_pct` | number | % | 省略 | 回收率（`used_kwh > 0.001` 时输出：`recovered_kwh / used_kwh * 100`，保留 1 位小数） |
| `avg_consumption_wh_km` | number | Wh/km | 省略 | 平均能耗（优先按真实表显掉电折算：`consumed_range * rated_consumption_wh_km / distance_km`，涵括空调与热管理并与 `range_efficiency_pct` 严格对应；无基准能耗或刚起步时回退 `net_kwh * 1000 / distance_km`，保留 1 位小数） |
| `estimated_cost` | number | 元 | 省略 | 估算电费（`unit_price > 0` 时优先按表显掉电折算电量计算，回退 `net_kwh * unit_price`，保留 2 位小数） |
| `range_efficiency_pct` | number | % | 省略 | 续航达成率（消耗表显续航 `>= 0.2 km` 且 `distance_km >= 0.2 km` 时输出：`distance_km / consumed_range * 100`，保留 1 位小数） |
| `actual_reachable_km` | number | km | 省略 | 预估实际可达里程（`当前剩余续航 * range_efficiency_pct / 100`，保留 1 位小数） |
| `speed_series` | number[] | km/h | 省略 | 速度趋势曲线（最多 72 个采样点，与 `power_series` 一一对应） |
| `power_series` | number[] | kW | 省略 | 功率趋势曲线（最多 72 个采样点，降采样时每段取绝对值峰值以保留加速/回收尖峰） |

#### 4. `charging`（`ChargingData`）

| 字段 | 类型 | 单位 | 可空/省略 | 说明 |
| --- | --- | --- | --- | --- |
| `active` | bool | - | 必填 | 是否正在充电中；`false` 表示最近一次已完成充电 |
| `charge_id` | uint | - | 省略 | Teslamate 数据库 `charging_processes.id` |
| `started_at_ms` | int64 | ms | 省略 | 充电开始时间戳 |
| `ended_at_ms` | int64 | ms | 省略 | 充电结束时间戳（仅已结束充电存在） |
| `duration_sec` | int64 | s | 必填 | 充电持续时长（充电中每秒推送更新） |
| `is_fast_charger` | bool | - | 省略 | 是否直流快充（结合 `fast_charger_present`、`fast_charger_type`、`charger_phases` 与电压/电流特征判断） |
| `fast_charger_type` | string | - | 省略 | 快充桩类型（如 `Supercharger`、`CCS`、`GBT`） |
| `charger_power_kw` | number | kW | 省略 | 当前充电桩输出功率 |
| `battery_power_kw` | number | kW | 省略 | 电池净入功率（取 `realtime.power_kw` 负值绝对值，直流快充下反映扣除加热/空调后的真实入池功率） |
| `charge_efficiency_pct` | number | % | 省略 | 实时充电效率（`battery_power_kw / charger_power_kw * 100`，上限 100%） |
| `charger_voltage_v` | number | V | 省略 | 当前交流充电电压（直流快充时车端 OBC 被旁路，通常为 0~2V） |
| `charger_current_a` | number | A | 省略 | 当前交流实际充电电流（直流快充时通常为 0） |
| `charger_phases` | int | 相 | 省略 | 充电相数（直流快充时通常为空或 0，交流慢充为 1 或 3） |
| `energy_added_kwh` | number | kWh | 必填 | 已充入电池电量（保留 2 位小数） |
| `energy_used_kwh` | number | kWh | 省略 | 桩表输出估算/统计耗电量（含电池加热与损耗，保留 2 位小数） |
| `start_battery_level` | number | % | 省略 | 充电起始电量 |
| `end_battery_level` | number | % | 省略 | 当前/结束电量 |
| `charge_limit_soc` | number | % | 省略 | 设定的充电上限百分比 |
| `start_range_km` | number | km | 省略 | 充电起始续航 |
| `end_range_km` | number | km | 省略 | 当前/结束续航 |
| `time_to_full_min` | int | 分钟 | 省略 | 车机上报的预计充满剩余分钟数 |
| `est_time_to_full_min` | int | 分钟 | 省略 | 结合有效电池容量与分段降功率包络曲线估算的剩余充满分钟数 |
| `charge_unit_price` | number | 元/kWh | 省略 | 本次充电生效单价（优先当前地理围栏单价 → 配置电价 → 最近同类型快/慢充单价 → 最近任意充电单价） |
| `estimated_cost` | number | 元 | 省略 | 充电费用（优先采用 Teslamate 实际结算 `cost`，否则按 `max(energy_used_kwh, energy_added_kwh) * charge_unit_price` 估算） |
| `power_series` | number[] | kW | 省略 | 充电功率趋势曲线（最多 72 个采样点） |

#### 5. `tpms`（`TPMSData`）

| 字段 | 类型 | 单位 | 可空/省略 | 说明 |
| --- | --- | --- | --- | --- |
| `fl` | number \| null | bar | 可空 | 左前轮胎压 |
| `fr` | number \| null | bar | 可空 | 右前轮胎压 |
| `rl` | number \| null | bar | 可空 | 左后轮胎压 |
| `rr` | number \| null | bar | 可空 | 右后轮胎压 |
| `updated_at_ms` | int64 | ms | 必填 | 胎压最近更新的 Unix 毫秒时间戳（未收到时为 `0`） |

### 核心计算与数据对齐说明

- **功率积分防跳变**：单次功率采样时间间隔上限为 `30s`，避免断流或重连期间长时间按旧功率误积分。
- **行程起点锚点校准**：进入行驶状态后会在 `1.5s` 和 `4s` 两次异步对齐 Teslamate 数据库中的活跃 `drives` 与首条 `positions` 锚点，避免 MQTT 首包滞后导致续航达成率或起始电量失真；若中途挂入 `P` 档结束行程后重新切入 `D` 档，会自动按新行程重新统计。
- **平均能耗与续航达成率统一口径**：`avg_consumption_wh_km` 与 `trip.estimated_cost` 优先按真实表显掉电折算（`consumed_range * rated_consumption_wh_km / distance_km`），涵盖空调与热管理功耗并与 `range_efficiency_pct` 严格对应；无车型基准能耗或刚起步（`< 0.2 km`）时回退功率积分；`used_kwh` / `recovered_kwh` / `recovery_rate_pct` 保持功率积分以区分驱动输出与动能回收。
- **直流快充识别与剩余时间估算**：结合 `fast_charger_present`、`fast_charger_type`、`charger_phases` 及电压/电流特征识别快充；直流快充提供 `battery_power_kw` 与 `charge_efficiency_pct`，`est_time_to_full_min` 结合有效电池容量估算与分段降功率曲线积分计算。
- **电价来源优先级**：行程电价优先使用 `TELEMETRY_UNIT_PRICE`（`> 0`），否则自动取最近一次有效充电平均单价；充电单价 `charge_unit_price` 按「当前地理围栏单价 → `TELEMETRY_UNIT_PRICE` → 最近同类型（快/慢充）有效单价 → 最近任意充电单价」顺序匹配，并在每次充电结束后自动刷新。
- **趋势降采样**：原始采样每 `2s` 记录一次（内存上限 4096 点并自动压缩），对外导出最多 `72` 点；速度取区间均值，功率取绝对值峰值以完整保留急加速与强动能回收尖峰。

---

## 版本说明

- `v1.1.1` - 支持**纯仪表盘模式**：留空 `API_TOKEN` 时自动静默关闭特特管家推送通知（不刷报错日志、跳过无用行程通知查库），同时保留充电结束电价与结算刷新
- `v1.1.0` - 新增实时遥测 HTTP 快照与 WebSocket 推送服务（支持 Bearer Token 鉴权、实时能耗/回收/达成率/可达里程/趋势曲线、四轮胎压、充电实时与历史回显、发车前上次行程回显及活跃行程数据库首点锚点校准）
- `v1.0.2` - 调整了通知中电量变化的格式（`+5.0%` → `+5%`）
- `v1.0.1` - 移除哨兵通知，新增充电开始通知，调整通知内容样式，优化推送逻辑
- `v1.0.0` - 初始版本，支持行程结束、充电结束、哨兵模式状态变更自动通知（该版本推送存在 Bug，不可用）

## 技术栈

- Go 语言
- GORM（PostgreSQL ORM）
- paho.mqtt.golang（MQTT 客户端）
- gorilla/websocket（WebSocket 推送服务）

## 本地开发

```bash
# 克隆项目
git clone https://github.com/wen-ryon/tete-manager-notifier.git

# 配置环境变量
cp .env.example .env
# 编辑 .env 文件

# 运行单元测试
go test -v ./...

# 启动服务
go run ./cmd/app
```

## License

MIT License
