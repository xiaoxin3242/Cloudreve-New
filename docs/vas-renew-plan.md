# 容量包续费 / 用户组套餐续费方案

> 状态：**方案已确认并定稿，待实施**（用户 2026-12-06 确认：§7 全部按建议执行 + 追加「续费入口必须有未过期包才显示」的前置条件；v4 追加「同组不同规格也要弹确认框」，据此补出第 7 项决策 `users.group_sku`；未改动任何代码）
> 日期：2026-12-06（v4）
> 涉及模块：`src/service/vas`、`src/inventory`、`src/service/refund`、`web/src/component/Pages/Shop`

## 0. 需求与修订结论

### 0.1 原始需求

1. **容量包**：现在重复购买直接新增一条包记录（叠加总额度），用户想「提前续费」做不到。购买时要能询问用户：续费已有容量包，还是新购叠加。
2. **用户组套餐**：同一用户组再次购买应该续费（顺延），而不是叠加。
3. **跨组切换**：原套餐未到期时购买其他用户组，购买前要提示「是否放弃原有权益」，提示里带原组名、到期时间、剩余天数。

### 0.2 关键修订（v2）

用户明确指示：

> 「还是分开做吧，不然不好处理退款」
> 「也就是一次只能续费一个容量包」

即**放弃「多选容量包 + 每包独立时长 + 合并一张订单付款」的设计**，改为：

> **一次续费 = 选中一个容量包 = 生成一张独立订单 = 一次付款独立完成**

技术根因（决定了这个约束是必须的，不是偷懒）：`src/service/refund/refund.go` 的 `revokeEntitlement` 对容量包的回滚方式是「在 `ListStoragePacks` 里找 `pack.PaymentID == payment.ID` 的那一条，然后 `DeleteStoragePackByID`」。这个语义天然要求 **1 订单 ↔ 1 容量包**。若一张单续费 3 个包，退款时无法知道该回滚哪一个 / 回滚几天。

所以本方案的所有设计都以「一单一包」为前提，**退款模块几乎零改动**（仅新增一个「续费回滚」分支，见 §5）。

### 0.3 v3 确认结论（2026-12-06）

用户拍板：**§7 全部按推荐执行**，并追加一条 UI 前置条件：

> 「出现 续费已有容量包和新购叠加 的前提是用户确实有未到期的容量包」

即**「续费 / 新购」这个二选一选项本身**，只在用户拥有「同规格 + 未过期 + 非永久」的容量包时出现。一个都没有时，弹窗与现状完全一致，**不出现任何模式切换控件**——避免给没东西可续的用户看到无意义的选择。

判定口径收敛为**四个条件同时满足**（§2.1.1 详述；下面代码块的 `pack.sku_id == 本次购买的 skuID` 在 `sku_id` 为 NULL 时天然为假，那就是「有 sku_id」这个条件）：

```
pack.sku_id != NULL                      // 条件 1：有 sku 标识（存量老包排除）
&& pack.expire_at != NULL                // 条件 2：非永久包
&& pack.expire_at > now                  // 条件 3：未过期
&& pack.sku_id == 本次购买的 skuID        // 条件 4：与本次购买的 SKU 同规格
```

四者缺一，该包就不进续费候选列表；候选列表为空 → 隐藏整个模式切换区。

### 0.4 已锁定的七项决策

| # | 决策项 | 结论 |
|---|---|---|
| 1 | 存量老包无 `sku_id` | **不可续费**，一律视为不匹配，只能新购叠加。不写回填脚本（按 name/size 猜规格有跨规格续费风险） |
| 2 | 已过期的同规格包 | **不可续费**。续费语义是「提前续」，过期了走新购 |
| 3 | 永久包（`expire_at` 为 NULL） | **隐藏续费入口**，不进候选列表，也不允许 `pack_mode=renew` 指向它 |
| 4 | 续费时长 spec | **与新购共用同一套 `durationSpecs`**，不引入「续费 spec 子集」配置 |
| 5 | 跨组 `confirm_switch` 后端校验 | **做**。前后端双校验，防直调接口绕过 |
| 6 | 续费单在后台的标识 | **只在订单名后缀「· 续费」**（拼在 `SpecLabel` 后）。不给 `payments` 加标记位，不做独立筛选 |
| 7 | 同组不同 SKU 的判定依据 | **给 `users` 加 `group_sku` 列**记录「当前订阅来自哪个 SKU」。存量用户该列为 NULL → **降级为不弹框（维持现状顺延）**，下次购买该组任意 SKU 时回写，此后即可正确判定。不猜历史规格（与决策 1 同一原则） |

### 0.5 v4 追加结论：同组不同规格同样需要确认（2026-12-06）

用户追加：

> 「同一个用户组但是不同规格也应该提示用户是否放弃之前的套餐才对」

这个问题**成立且比跨组更容易被忽略**，原因在 §1.2 已取证：`applyGroupProduct` 的续费判定条件是 `currentGroup == groupID`，**只比较 `users.group_users`（组 ID），完全不看 SKU 的 `ID`**。而 `groupProductConfig` 里 `ID` 与 `GroupID` 是两个独立字段，**多个 SKU 可以共享同一个 `group_id`**（典型：`高级会员-月卡` 与 `高级会员-年卡` 都是 `group_id=3`）。

于是同一组切规格时：

- 前端不弹框（组相同，`currentGroup == targetGroup`）；
- 后端 `applyGroupProduct` 走同组分支，`expire = currentExpire.Time` 再 `AddDate(0,0,days)`，即把新年卡的 365 天**叠加在月卡剩余时间之上**；
- 结果与用户预期（换规格 = 放弃旧套餐）完全相反。

**语义分叉结论**（本方案的定义）：

| 情形 | 语义 | 到期时间计算 | 是否确认 |
|---|---|---|---|
| 组相同 + SKU 相同 | **真续费** | `现有到期 + N 天`（顺延） | ❌ 不弹框，文案改「立即续费」 |
| 组相同 + SKU 不同 | **换规格**（= 放弃原套餐） | `now + N 天`（**覆盖，不叠加**） | ✅ 弹确认框 |
| 组不同 | **换组** | `now + N 天`（覆盖） | ✅ 弹确认框 |

**实现前提（本轮新发现的数据缺口）**：`users` 表**没有任何列记录「当前订阅是哪个 SKU」**。`applyGroupProduct` 只写 `group_users` / `previous_group` / `group_expires`。因此「同组不同 SKU」在当前数据模型下**无法判定** —— 必须先给 `users` 加 `group_sku` 列，详见 §3.3。

## 1. 现状调研结论（全部为代码取证）

### 1.1 容量包

| 项 | 现状 | 位置 |
|---|---|---|
| 表结构 | `storage_packs(id, name, active_since, expire_at, size, user_storage_packs, payment_id)` | `inventory/pro_migrate.go:85` |
| 结构体 | `StoragePack{ID, Name, Size, ActiveSince, ExpireAt, UserID, PaymentID, SKUID, RenewLog}`（后两个已补） | `inventory/vas.go:58` |
| 创建 | `CreateStoragePack` **只有 INSERT**（已带 `sku_id` 列）；续费走新增的 `RenewStoragePack`（`:1067`） | `inventory/vas.go:865` |
| 履约 | `case ProductTypeStorage`：算出 `size` 与 `expire` 后 INSERT 一条新包 | `service/vas/service.go:2379` |
| 总额度 | 未过期包求和 | 既有逻辑 |
| **有无 sku 标识** | **没有**。`storage_packs` 表无 `sku_id`，无法从库里判断「哪些包是同一规格」 | — |

**结论**：容量包当前只有「叠加」这一条路径，续费功能既可以走「UPDATE 已有包的 `expire_at`」，也可以走「新增一条只含时长的包」，但后者会让用户在设置页看到一堆碎片包，体验差。本方案选 **UPDATE 顺延**（详见 §3.3），代价是要给退款加一个续费回滚分支。

### 1.2 用户组套餐

`applyGroupProduct`（`service/vas/service.go:2737`）现有**四个**分支（`:2788` / `:2796` / `:2800` / `:2814`）：

```go
if days <= 0 {                                                 // ← :2788 永久授予，必须先于下面三支
    `UPDATE users SET group_users = ?, group_expires = NULL`+skuSet+` WHERE id = ?`
} else if sub.GroupID != groupID {                             // ← :2796 跨组：原剩余时间作废
    `UPDATE users SET group_users = ?, previous_group = ?, group_expires = ?`+skuSet+` WHERE id = ?`
} else if sub.SKU != "" && skuID != "" && sub.SKU != skuID {   // ← :2800 同组换规格
    `UPDATE users SET group_expires = ?, previous_group = ?`+skuSet+` WHERE id = ?`
} else {                                                       // ← :2814 续费 / 叠加
    `UPDATE users SET group_expires = ?`+skuSet+` WHERE id = ?`
}
```

四个分支都走同一个 `skuSet`（`:2776-2782`）：只有 `skuID != ""` 才追加 `, group_sku = ?`。礼品码路径传 `skuID == ""`，因此**不会把用户手上套餐的规格抹掉**。

> **`days <= 0` 这个短路必须原样保留在最前面**（§3.2.4 已标注）。原因：`durationDays(0) = 0`（`:2042`）意味着「永久套餐」SKU 的 `props.duration` 就是 `0`。如果四路分支改造时丢掉这个短路，永久 SKU 会落进续费分支，被 `AddDate(0,0,0)` + 顺手写入 `group_sku`，结果从「永久」变成「到期时间不变（可能为 NULL）」，语义全错。

**起点取证（改造前的原始形态，仅供理解为何要加 `skuID`）**：改造前续费分支的判定是

```go
if sub.GroupID == groupID && sub.Expire.Valid && sub.Expire.After(now) {
    expire = *sub.Expire              // ← 只看组 ID，不看 SKU ID
}
```

改造前函数签名 `applyGroupProduct(c, userID, groupID, days)` **根本没有 `skuID` 参数**，`case ProductTypeGroup`（`:2490`）也不传 SKU ID（只解 `props.GroupID` / `props.Duration`）。而 `groupProductConfig`（`:619`）里 `ID` 与 `GroupID` 分离，**多个 SKU 可共享同一 `group_id`**。本轮已补上 `skuID` 形参并在 `:2800` 分支里比对。

结论：
- **同组同 SKU 续费**（顺延）：`:2814` 分支。后端已支持，无需改代码，只需在 UI 上把「到期时间将从 X 顺延到 Y」说清楚。
- **同组不同 SKU 已改为「放弃旧时长、从今天重新起算」**：`:2800` 分支。弹框确认后把 `previous_group` 写成组自己，退款侧据此判定不可退（§5.4）。**已实现。**
- **跨组切换是直接覆盖**，原剩余天数作废 —— 需求 3 要拦的地方，`:2796` 分支。
- **`users.group_sku` 已补**：`EnsureVASColumns`（`inventory/pro_migrate.go`）加了这一列；`vas.GetUserGroupExpiry`（`inventory/refund.go:609`，SELECT 在 `:611`）已返回它，`refund.go:216` 消费。`admin/user_pro.go` 与 `setting.go:147`（`cancelUserMembership` 前的读取）不消费这个字段，故未扩。详见 §3.4。

### 1.3 定价 / spec 链路（可直接复用）

- `resolveProduct`（`:1961`）组装 props：storage = `{id, name, size, duration, time}`，group = `{id, name, group_id, duration, time}`
- `applyDurationSpec`（`:498`）按 `specID`（= 天数）选出 `productSpec`，设 `rp.SpecLabel`、`rp.Price = discountPrice(chosen.Price, effectiveDiscount)`、`props["duration"]`、`props["time"]`、`rp.SpecApplied = true`
- `discountPrice(p, d) = (p*d + 50) / 100`；`normalizeDiscount` 把 `≤0` 或 `≥100` 归 100
- `CreatePaymentService.Create`（`:934`）里 `if product.SpecApplied { quantity = 1 }` —— **续费订单天然该走这条链路**，前端已实现 `spec: String(selectedSpec.days)`，后端已实现「按 spec 服务端定价，不相信前端传的价格」

**结论**：续费单的定价、折扣展示、订单创建全部复用现有 spec 机制，**不需要新的计价代码**。

### 1.4 退款回滚

`revokeEntitlement` 三分支：

| 类型 | 回滚方式 | 位置 |
|---|---|---|
| group | `RefundGroupDays(user, group, days)` → `group_expires -= days`；若结果在过去则回退 `previous_group` 并把 `group_expires` 置 NULL | `inventory/refund.go:498` |
| storage | 找 `pack.PaymentID == payment.ID` 的包并删除 | `refund.go` |
| points | `ChangeCredit` 负数 | — |

开关：`cfg.CancelMembership` / `cfg.CancelStorage`。

**结论**：`RefundGroupDays` 的「减天数」正是续费回滚要的语义，容量包续费回滚可以照抄这个思路（见 §5.2）。

### 1.5 列迁移机制

`EnsureVASColumns`（`inventory/pro_migrate.go:903`）维护一个 `columns []column{table, name, mysql, pg, other}` 数组（`:917`），用 `existsColumn()`（`:1047`）探测后按方言 ALTER。

> **注意**：`storage_packs.payment_id` 本身就不在 CREATE TABLE 里，是靠这个数组补上的：
> `{"storage_packs", "payment_id", "BIGINT NULL", "bigint NULL", "integer NULL"}`

**结论**：新增 `storage_packs.sku_id` **只需在数组里加一行**，MySQL / PostgreSQL / SQLite 三方言自动覆盖，存量数据为 NULL（旧包无法识别规格 → 一律不可续费，见 §7 决策 1）。

### 1.6 前端现状

| 位置 | 现状 |
|---|---|
| `PurchaseDialog.tsx`（836 行） | props 含 `specs / discount / purchaseNotice / duration / priceCashUnit / pricePoints`；`specsMode = !!specs && specs.length > 0`；`effectivePriceUnit = discountedSpecPrice(selectedSpec.price, selectedSpec.discount ?? discount)`；下半单 payload 带 `spec: String(selectedSpec.days)` |
| `Shop.tsx`（453 行） | `openPurchase({type, name, productID, priceCashUnit, pricePoints, duration, specs: hasDurationSpecs(product) ? product.specs : undefined, discount, purchaseNotice})` |
| `StorageSetting.tsx:170` | `packs` 来自 `setting.storage_packs`，另 `dispatch(getStoragePacks())` 拉 `/user/storagePacks` |
| `ProfileSetting.tsx` | 已在展示 `group_expires`，可作为跨组弹窗的数据源 |
| `api/site.ts:139/158/193` | `StorageProduct`、`GroupProduct`、`discountedSpecPrice`、`hasDurationSpecs` |
| `api/dashboard.ts:540+` | `StoragePack{id,name,size,active_since?,expire_at?}`、`CreatePaymentService{type?,sku_id?,spec?,quantity?,...}` |
| `api/user.ts:148` | `storage_packs?: StoragePack[]`（`/user/setting` 已带回） |

**结论**：前端已有「spec 下拉 + 扫线原价 + 优惠价 + 折扣徽标」的完整 UI（`PurchaseDialog.tsx:678-798`），容量包续费的时长选择直接复用这套组件，只需新增「续费 / 新购」模式切换与包选择列表。

## 2. 方案 A：容量包续费

### 2.1 交互流程

#### 2.1.1 前置门控（v3 硬性规则：没有未过期包就完全不出现这个选项）

**整块「续费已有容量包 / 新购叠加」二选一区域，只在 `renewablePacks.length > 0` 时渲染。** 候选列表四个条件 AND：

```ts
const renewablePacks = (user.storage_packs ?? []).filter(
  (p) =>
    !!p.sku_id &&                          // 条件 1：有 sku 标识（v3 决策 1：存量包为 NULL 直接排除）
    !!p.expire_at &&                       // 条件 2：非永久包（v3 决策 3）
    new Date(p.expire_at) > new Date() &&  // 条件 3：未过期（v3 决策 2）
    p.sku_id === currentSKU                // 条件 4：与本次购买的 SKU 同规格
);
```

**候选列表为空时**：不渲染模式切换控件、不渲染包列表，payload 里不出现 `pack_mode` / `pack_id`（服务端按空值走新购叠加），整个弹窗与 v4.21.88 现状**视觉完全一致**，用户不会看到「你有 0 个可续费包」这类噪音。

**边界情形对照表**：

| 用户持有的包 | 是否显示二选一 | 说明 |
|---|---|---|
| 同规格 + 未过期 + 非永久 | ✅ 显示 | 标准续费场景 |
| 同规格 + 已过期 | ❌ 不显示 | v3 决策 2：过期只能新购，避免「复活」包还要处理 `active_since`。**这一行实际是防御性判断**：`ExpireStoragePacks`（`inventory/vas.go:994`）是物理 `DELETE FROM storage_packs WHERE expire_at IS NOT NULL AND expire_at <= ?`，过期包通常已被定时任务删掉，正常流程走不到这里 |
| 同规格 + 永久（`expire_at` NULL） | ❌ 不显示 | v3 决策 3：永久包续费无意义 |
| 同规格 + 无 `sku_id`（老包） | ❌ 不显示 | v3 决策 1：不猜规格，降级为新购叠加 |
| 不同规格（500G vs 1TB） | ❌ 不显示 | 跨规格不能续，只能新购 |
| 一个包都没有 | ❌ 不显示 | 首次购买，天然新购 |

> 服务端必须独立做同样判定，不能只信前端。前端门控是体验，服务端校验是安全边界 —— 见 §2.4 的四道校验。

#### 2.1.2 有候选包时的界面

```
┌──────────────────────────────────────────────┐
│  购买 容量包 · 1TB                             │
│                                              │
│  ● 续费已有容量包     ○ 新购叠加                │
│  ┌────────────────────────────────────────┐  │
│  │ ○ 1TB 包   到期 2027-03-15  剩 103 天    │  │
│  │   └ 续费时长 [ 30 天 ▾ ]  原价 ¥30  ¥27(9折)│
│  │ ○ 1TB 包   到期 2026-08-02  剩  45 天    │  │
│  │   └ 续费时长 [ 90 天 ▾ ]  原价 ¥90  ¥72(8折)│
│  └────────────────────────────────────────┘  │
│                                              │
│  ○ 新购叠加：新增一条 1TB 包，与原包并行计时     │
└──────────────────────────────────────────────┘
```

要点：

- **默认选中「续费已有容量包」**（用户既然有可续的包，续费通常是本意），并默认选中**最早到期**的那个包（最需要续）。
- **列表按 `expire_at` 升序**，最早到期的排最前。
- **单选**：包列表是 radio（不是 checkbox）。一次只能选中一个包续费。
- **每行独立下拉**：选中某行后，该行下方展开时长下拉（复用 `durationSpecs`）与价格展示（原价划线 + 现价 + 折扣徽标，与 `PurchaseDialog.tsx:678-798` 现有样式一致）。未选中的行不显示下拉，保持列表清爽。
- **点「立即支付」只提交当前选中包的续费单**，付款成功后弹窗关闭，`Shop.tsx` / `StorageSetting.tsx` 刷新包列表。如果用户想续费第二个包，需要再进一次弹窗 —— 这就是用户要的「分开做」。
- **选「新购叠加」时**：隐藏包列表与时长下拉，此时 payload 里**不出现** `pack_mode` / `pack_id`（服务端在 `pack_mode == ""` 分支走新购叠加，没有 "new" 这个取值），回到现有的新购流程（该 SKU 若有 `durationSpecs`，仍按新购的方式选时长）。

### 2.2 落库方式：UPDATE 顺延

续费订单付款到账后，后端做的不是 INSERT，而是：

```sql
UPDATE storage_packs SET expire_at = ? WHERE id = ?
```

新的 `expire_at` 计算规则（与 `applyGroupProduct` 同组分支一致）：

| 原包状态 | 新到期时间 |
|---|---|
| `expire_at > now`（未过期） | `expire_at + N 天`（在现有到期日上顺延） |
| `expire_at` 为 NULL（永久包） | **不允许走到这里**（v3 决策 3：永久包被排除在续费候选之外，服务端校验会拒绝，见 §2.4） |
| `expire_at <= now`（已过期） | **不允许走到这里**（v3 决策 2：过期包走新购，服务端校验会拒绝） |

`size` 不变。`payment_id` **不能覆盖**（否则旧订单的退款会找不到包），续费订单的归属另存（见 §2.3）。

### 2.3 数据模型变更

`storage_packs` 加两列，通过 `EnsureVASColumns` 的 `columns` 数组各加一行即可（三方言自动 ALTER）：

| 列 | 类型 | 用途 |
|---|---|---|
| `sku_id` | `VARCHAR(64) NULL` / `text NULL` | 该包来源的 SKU ID。用于判断「同规格」（用户前端列表与后端校验都靠它） |
| `renew_log` | `TEXT NULL`（JSON 数组） | 续费流水：`[{"payment_id":123,"days":30,"from":"2027-03-15","to":"2027-04-14","at":"..."}]`。退款时按 `payment_id` 查这条流水并倒扣 |

> 为什么不用关联表？因为 `storage_packs` 是轻量表，且续费笔数不会多；用 JSON 数组避免引入新表和新的迁移逻辑。退款查询时在 Go 侧反序列化匹配即可。

`sku_id` 的写入时机：`CreateStoragePackArgs`（`inventory/user.go:151`）加 `SKUID string` 字段，履约时从 `payment.PriceID` 传入（`payment.PriceID` 就是下单时的 `skuID`，已有值）。

> 存量包 `sku_id` 为 NULL：前端「同规格」匹配时，NULL 的包**一律视为不匹配**，即老用户看不到续费选项（降级为现状的新购叠加）。这是安全的降级，不会误伤已有数据。

### 2.4 API 契约

`POST /api/v4/user/payment`（即 `CreatePaymentService.Create`，`service/vas/service.go:934`）入参扩展：

```go
type CreatePaymentService struct {
    // ... 现有字段 ...
    Product *CreatePaymentProduct `json:"product" binding:"required"`
    // 新增
    PackMode string `json:"pack_mode"` // 仅接受 "" 与 "renew"；见下方说明
    PackID   int    `json:"pack_id"`   // 续费目标包 ID，pack_mode=renew 时必填
}
```

> ⚠️ **`pack_mode` 只有两个合法取值：空串与 `"renew"`，没有 `"new"`。**
> 「新购叠加」不靠任何标记值表达，而是**直接省略 `pack_mode` / `pack_id` 两个字段**，落进 `case ""` 的旧行为。
> 这不是风格偏好，是硬约束：`switch` 的 `default` 分支返回 `Invalid storage pack mode`，所以任何多传的标记值（包括看似更明确的 `"new"`）都会让**下单 100% 失败**。前端曾按早前版本发 `"new"`，导致「有可续费包但选择叠加新包」的买家必然被拒——前端与 `web/src/api/dashboard.ts` 的类型均已收敛为只允许 `"renew"`。

后端校验（在 `Create` 的 storage 分支里，`resolveProduct` 之后）。**这四道校验与前端四项门控一一对应，是同一套规则的服务端复刻**：

```go
switch s.PackMode {
case "":
    // 未传 = 新购叠加：走原有 INSERT 路径，不校验 pack_id（传了也忽略）
case "renew":
    // ① 包存在 + 属于当前用户
    pack, err := dep.VASClient().GetStoragePack(c, s.PackID)
    if err != nil || pack.UserID == nil || *pack.UserID != userID {
        return nil, serializer.NewError(serializer.CodeParamErr, "storage pack not found", nil)
    }
    // ② 非永久 + 未过期（对应用户门控条件 2、3；决策 2、3）
    if pack.ExpireAt == nil || !pack.ExpireAt.After(time.Now()) {
        return nil, serializer.NewError(serializer.CodeParamErr,
            "storage pack is permanent or expired, cannot renew", nil)
    }
    // ③ 同规格（对应用户门控条件 1、4；决策 1）
    if pack.SKUID == "" || pack.SKUID != skuID {
        return nil, serializer.NewError(serializer.CodeParamErr,
            "storage pack does not match this product", nil)
    }
    // ④ 必须选了时长（续费不能续「永久」）
    if !product.SpecApplied {
        return nil, serializer.NewError(serializer.CodeParamErr, "duration spec required to renew", nil)
    }
    // ⑤ 把 renew_pack_id 合并进 props（供 fulfillPayment 与退款使用）
    //    注意：resolvedProduct.Props 是 json.RawMessage（service.go:415），**没有 Extra 字段**，
    //    必须走「unmarshal → 塞 key → marshal」——与 applyDurationSpec:510-520 修改 duration 是同一手法。
    merged := map[string]any{}
    if len(props) > 0 {
        if err := json.Unmarshal(props, &merged); err != nil {
            return nil, serializer.NewError(serializer.CodeParamErr, "invalid product props", nil)
        }
    }
    merged["renew_pack_id"] = pack.ID
    if props, err = json.Marshal(merged); err != nil {
        return nil, serializer.NewError(serializer.CodeParamErr, "invalid product props", nil)
    }
default:
    return nil, serializer.NewError(serializer.CodeParamErr, "Invalid storage pack mode", nil)
}
```

> 上面 `props` 变量的类型是 `json.RawMessage`。现有链路里 `props := s.ProductProps`（`:972`），再由 `props = product.Props`（`:982`）覆盖为服务端组装值；续费分支在 `:982` 之后做上面的合并，`json.RawMessage` 能直接接住 `json.Marshal` 的 `[]byte` 返回值。
>
> **④ 可以不用单独写**：若该 SKU 配了 `specs_enabled`，`applyDurationSpec`（`:477-480`）在 `specID` 为空时会直接报 `"Duration spec is required for this product"`，续费天然强制选时长。保留这个 `SpecApplied` 判断是为了在「SKU 没配 specs」时明确拒绝续费（避免续一个 `duration=0` 的永久单）。

> 全部在服务端重算，不接受前端传的任何价格/天数。
> **状态更新**：`VASClient`（`inventory/vas.go:202`）里 `CreateStoragePack`（`:233`）/ `ListStoragePacks`（`:235`）/ `RenewStoragePack`（`:239`）/ `RenewStoragePackRollback`（`:242`）/ `ExpireStoragePacks`（`:246`）/ `GetStoragePackByID`（`:354`）**均已存在**。下面这段只作为当初的起点留存，实际接口名是 `GetStoragePackByID` 而非 `GetStoragePack`：
>
> ```go
> // inventory/vas.go:202 VASClient 接口（已实现，名称为 GetStoragePackByID，位置 :354）
> GetStoragePack(ctx context.Context, id int) (*StoragePack, error)
> ```
>
> 也可以复用 `ListStoragePacks` 后在内存里筛，但续费是低频写操作，加个单查更清晰。另外 `RenewStoragePack`（§2.5）与 `RenewStoragePackRollback`（§5.2）也都要进这个接口。

**不新增接口**，改为扩展现有的两个响应结构（改动最小，且前端已有数据源）：

| 结构 | 位置 | 新增字段 |
|---|---|---|
| `StoragePack`（后端 inventory） | `inventory/vas.go:58` | **已完成**：`SKUID string`（`:67`）、`RenewLog string`（`:71`）；`scanStoragePack`（`:937`）的 SELECT 与 `Scan` 已按列序同步扩 |
| `StoragePackResponse` | `service/vas/service.go:204` | `SKUID string \`json:"sku_id"\``、`RemainDays int \`json:"remain_days"\``（`expire_at` 为 NULL 时给 `0`） |
| `user.StoragePack`（后端 setting） | `service/user/response.go:52` | `SKUID string \`json:"sku_id,omitempty"\``、`RemainDays int \`json:"remain_days"\`` |
| `StoragePack`（前端） | `web/src/api/dashboard.ts:551` | `sku_id?: string`、`remain_days?: number` |

> ⚠️ **最容易漏的一步**：`service/user/setting.go:393-402` 是**手工逐字段拷贝**（`pack.ID` / `pack.Name` / `pack.Size` / `pack.ActiveSince` / `pack.ExpireAt`），不是结构体整体赋值。`user.StoragePack` 加了新字段后，**必须在这个循环里同步补两行**，否则 `/user/setting` 永远返回不了 `sku_id`，前端 §2.1.1 的门控条件 1 恒为假，整个续费入口都不会出现：

```go
// service/user/setting.go:393 附近，紧贴现有的逐字段拷贝
settings.StoragePacks = append(settings.StoragePacks, StoragePack{
    ID:          pack.ID,
    Name:        pack.Name,
    Size:        pack.Size,
    ActiveSince: pack.ActiveSince,
    ExpireAt:    expireAt,
    SKUID:       pack.SKUID,                                              // 新增
    RemainDays:  calcRemainDays(expireAt),                                // 新增
})
```

前端拿 `/user/setting` 已返回的 `storage_packs` 直接在内存里按 §2.1.1 的四个条件过滤，**不发额外请求**。

> 之所以放弃新接口：`/user/setting` 本来就带 `storage_packs`，`StorageSetting.tsx` 已在消费；加两个字段就能满足过滤需求，不值得为它多一条路由、多一次 RTT。

### 2.5 履约改造

`fulfillPayment` 的 `case ProductTypeStorage`（`service/vas/service.go:2379`）加一个前置分支。

现有 storage 分支的局部 props 是**匿名 struct**（`:2245-2249`），字段为 `Size / Duration / Name`，**没有 `Extra`**。所以第一步是给这个 struct 加字段（`json.Unmarshal` 时多出来的 key 会被忽略，加一个 `RenewPackID` 就能接住 §2.4 合并进去的 `renew_pack_id`）：

```go
// service/vas/service.go:2380 原 struct
props struct {
    Size     int64  `json:"size"`
    Duration int    `json:"duration"`
    Name     string `json:"name"`
    RenewPackID int `json:"renew_pack_id"`   // ← 新增
}
```

然后在原有的 INSERT 逻辑**之前**插入续费短路：

```go
if props.RenewPackID > 0 {
    // 续费：UPDATE expire_at，不新建包
    if _, err := dep.VASClient().RenewStoragePack(c, &inventory.RenewStoragePackArgs{
        PackID:    props.RenewPackID,
        Days:      props.Duration,
        PaymentID: payment.ID,
    }); err != nil {
        return err
    }
    // audit：复制现有 :2288-2298 的 LogEntry 块，只把 Reason 改成 "renew"
    entry := audit.LogEntry{
        PaymentID:   int64(payment.ID),
        StorageSize: props.Size,
        Reason:      "renew",              // 原为 "purchase"
        Name:        props.Name,
        SKU:         payment.PriceID,      // 保留，方便对账
    }
    audit.Record(c, audit.EventStorageAdded, entry, audit.WithUser(userID))
    return nil
}
// 否则走原有 INSERT 路径（:2251 起，`size = props.Size * payment.Qyt` → `CreateStoragePack`）
```

> **注意 `size` 的取值差异**：新购路径是 `size = props.Size * payment.Qyt`，而续费时 `quantity` 已被 `Create:966-968` 强制成 `1`（`SpecApplied` 为真），所以 `props.Size` 与 `props.Size * payment.Qyt` 在这里等价；但 audit 里要跟着用同一个表达式，别一处乘一处不乘。

`RenewStoragePack` 新增于 `inventory/vas.go`（并加入 `VASClient` 接口，见 §2.4）：

```go
type RenewStoragePackArgs struct {
    PackID    int
    Days      int
    PaymentID int
}

func (c *Client) RenewStoragePack(ctx context.Context, args *RenewStoragePackArgs) (*StoragePack, error) {
    // 事务内：
    // 1. SELECT expire_at, renew_log FROM storage_packs WHERE id = ? FOR UPDATE
    // 2. newExpire = expire_at.AddDate(0, 0, args.Days)
    // 3. 追加 renew_log 条目（payment_id / days / from / to）
    // 4. UPDATE storage_packs SET expire_at = ?, renew_log = ? WHERE id = ?
}
```

事务 + 行锁是必须的（两个并发续费单不能读到同一个 `expire_at` 然后各自 `+N` 覆盖掉对方）。

`audit.Record` 也要区分：现有履约记 `Reason: "purchase"`，续费应记 `Reason: "renew"` 并在 `SKU` 里保留 `payment.PriceID`，方便后台对账。

## 3. 方案 B：用户组套餐续费

### 3.1 同组同规格续费：到期时间顺延，只改文案

**仅当「组相同 + SKU 相同」时**（v4 收窄，见 §0.5），`applyGroupProduct` 现有同组分支已经是顺延，语义正确。这一支要做的只有前端：

- 用户当前组与购买目标组一致**且 SKU 一致**时，按钮文案从「立即购买」改为「立即续费」；
- 主信息区显示：「当前套餐有效期至 **2027-03-15**，续费 **30** 天后将顺延至 **2027-04-14**」；
- 需要的数据 `group_expires` 已在 `/user/setting` 返回值里，`group_users` / `group_sku` 需按 §3.3 补上。

> **v4 修正**：v3 这里写的是「需求 2 实际上只是文案工作，后端不需要动」。该结论在 v4 下**只对 `renew` 这一支成立**——后端仍要动，因为要新增 `switch_sku` 分支（§3.2.4）并写 `group_sku`（§3.3.1）。不要按 v3 的口径以为组套餐后端零改动。
>
> 另外「同组」不等于「续费」：组相同但 SKU 不同是**换规格**，走 §3.2 的弹框与覆盖分支。

### 3.2 切换确认弹窗（跨组 + 同组跨规格，v4 扩展）

#### 3.2.1 触发条件：从「组不同」扩展为「不是同一份订阅」

判定能不能叫「续费」，唯一标准是**目标 SKU 与当前生效订阅是不是同一个 SKU**，而不是组 ID 是否相同：

```ts
// 当前用户的生效订阅信息（见 §3.3 的数据透出）
const isSameSubscription =
  !!user.group_expires && new Date(user.group_expires) > new Date() &&  // 当前订阅未到期
  currentGroup === targetGroup &&                                       // 组相同
  !!currentSku && currentSku === targetSku;                             // 且 SKU 相同

// 需要弹确认框 = 当前订阅未到期 && 不是同一份订阅
const needConfirm = !!user.group_expires
  && new Date(user.group_expires) > new Date()
  && !isSameSubscription;
```

对照表（与 §0.5 的语义分叉表一一对应）：

| 组 | SKU | 到期状态 | 语义 | 弹框 | 到期时间 |
|---|---|---|---|---|---|
| 相同 | 相同 | 未到期 | 真续费 | ❌ | 现有到期 `+ N 天` |
| 相同 | **不同** | 未到期 | **换规格** | ✅ | `now + N 天` |
| 相同 | 不同 | **已过期 / 无到期** | 重新购买 | ❌ | `now + N 天`（无既有权益可放弃） |
| **不同** | 任意 | 未到期 | 换组 | ✅ | `now + N 天` |
| **不同** | 任意 | 已过期 / 无到期 | 首次买该组 | ❌ | `now + N 天` |
| 相同 | `currentSku` 为 NULL（存量老用户） | 未到期 | 无法判定 → **降级为真续费** | ❌ | 现有到期 `+ N 天`（维持现状） |

> 最后一行的降级是有意的：`group_sku` 是 v4 新列，存量用户为 NULL。此时既不能猜规格（与决策 1 同一原则），也不能保守地一律弹框（会把正常续费的月卡用户每次都吓一遍）。**降级为顺延，并在本次购买时回写 `group_sku`**，下一次购买即可正确判定。

#### 3.2.2 弹窗界面

跨组（换组）时：

```
┌──────────────────────────────────────────────┐
│  ⚠ 确认切换用户组                              │
│                                              │
│  你将离开当前用户组「高级会员」                  │
│  该套餐到期时间：2027-03-15                     │
│  剩余天数：103 天                               │
│                                              │
│  切换后，上述剩余权益将立即失效且不予退还。       │
│                                              │
│         [ 取消 ]        [ 确认放弃并切换 ]      │
└──────────────────────────────────────────────┘
```

同组跨规格（v4 新增，标题与措辞不同 —— 用户没换组，换的是套餐规格）：

```
┌──────────────────────────────────────────────┐
│  ⚠ 确认更换套餐规格                            │
│                                              │
│  你将放弃当前套餐「高级会员 · 月卡」              │
│  套餐到期时间：2027-03-15                       │
│  剩余天数：103 天                               │
│                                              │
│  更换为「高级会员 · 年卡」后，剩余 103 天         │
│  将不再保留，新套餐从今天起算 365 天。            │
│                                              │
│         [ 取消 ]        [ 确认放弃并更换 ]      │
└──────────────────────────────────────────────┘
```

要点：
- 两种弹窗**共用同一个组件**，只切换标题、第二行「你将离开 X / 你将放弃 X」和按钮文案；
- 「剩余天数」由前端按 `Math.ceil((expire - now) / 86400000)` 现算（`ProfileSetting.tsx` 已有类似展示）；
- 还要展示**目标套餐的到期预览**（`today + N 天`），让用户看清「放弃 103 天换 365 天」不是划算与否的判断，而是清楚代价；
- 前端拿不到组名时降级为 `#${groupID}`，不阻塞流程。

确认后，下单 payload 追加 `confirm_switch: true`。

#### 3.2.3 后端校验（v4 决策 7：扩到 SKU 维度）

在 `Create` 的 group 分支加校验（**决策 5：已确认要做**，防止绕过前端直调接口）：

```go
if !s.ConfirmSwitch {
    // 复用 applyGroupProduct 已有的同一次查询：SELECT group_users, group_expires FROM users WHERE id = ?
    if groupExpires.Valid && groupExpires.Time.After(now) {
        sameSubscription := currentGroup == targetGroup && currentSKU != "" && currentSKU == skuID
        if !sameSubscription {
            return nil, serializer.NewError(serializer.CodeParamErr,
                "current subscription is still active, confirm_switch required", nil)
        }
    }
}
```

> 注意与 v3 版本的差别：v3 写的是 `currentGroup != targetGroup && groupExpires.After(now)`，**同组不同 SKU 会漏过**。v4 改为「先判是否有生效订阅，再判是不是同一份订阅」，判定方向反转后天然覆盖两种情形。
> 服务端不信前端传的 `currentSku`，自己按 `userID` 查库（`group_sku` 列）。

前端捕获这个错误码后自动打开确认框（而不是只靠前端拦截）。

#### 3.2.4 `applyGroupProduct` 的改造（同组跨规格不再叠加）

函数签名加 `skuID string`，判定改为三路。**注意最外层的 `days <= 0` 短路必须原样保留在最前面**（见 §1.2）：

```go
func applyGroupProduct(c context.Context, userID, groupID, days int, skuID string) error {
    // ... 现有校验（groupID<=0 / drv==nil / group 存在性 / 用户信息查询 → 多查一列 group_sku）...

    if days <= 0 {                              // ← 必须最前，不能挪进 switch
        // 「永久套餐」：group_users 覆盖，到期时间置空
        `UPDATE users SET group_users = ?, group_expires = NULL, group_sku = ? WHERE id = ?`
        // 注意：这里也要写 group_sku（三路都要写，见要点 3）
        return exec(...)
    }

    action := "renew"
    if currentGroup != groupID {
        action = "switch_group"          // 换组
    } else if currentSKU != "" && skuID != "" && currentSKU != skuID {
        action = "switch_sku"            // 同组换规格
    }

    switch action {
    case "renew":
        expire := now
        if currentExpire.Valid && currentExpire.Time.After(now) {
            expire = currentExpire.Time
        }
        expire = expire.AddDate(0, 0, days)
        `UPDATE users SET group_expires = ?, group_sku = ? WHERE id = ?`
    case "switch_sku":
        // 覆盖：不叠加。previous_group 不动（组没变，回退无意义）
        `UPDATE users SET group_expires = ?, group_sku = ? WHERE id = ?`  // expire = now + days
    case "switch_group":
        `UPDATE users SET group_users = ?, previous_group = ?, group_expires = ?, group_sku = ? WHERE id = ?`
    }
}
```

三个要点：

1. **`switch_sku` 把 `previous_group` 写成当前组本身**（实施时修正，原为「不写」）。原因：`previous_group` 有两个消费者，都把它当「回退目标」——
   - `cancelUserMembership`（`setting.go:173`）：`targetGroup = previous_group`，写成当前组后回退到同组 = 组不变、只清空 `group_expires`，正是用户「取消会员但保留组」的预期；
   - `RefundGroupDays`（`inventory/refund.go:540-547`）：减天数减到过去时 `fallback = previous_group`，写成当前组后同样是「组不变、到期清空」，符合 §5.4「只减天数、规格不回退」。

   > 若按原方案不写，`switch_sku` 订单退款时会回退到**更早某次跨组切换留下的 `previous_group`**（甚至 `previous_group` 为 NULL 时掉到默认注册组），比「规格不回退」严重得多，属于真实缺陷。原方案担心的 `group_users == previous_group` 并非脏状态，而是本分支想要的结果。

2. **`switch_sku` 与 `switch_group` 的到期时间都是 `now + days`**，不走顺延分支。这正是「放弃原有权益」在数据上的落地。
3. **`group_sku` 在四条路径（永久短路 / renew / switch_sku / switch_group）上都要写**，否则老用户永远停在 NULL 的降级状态。礼品码传入空 `skuID` 时**不覆盖** `group_sku`（拼出的 SQL 不带这一列），避免一次赠送抹掉用户仍持有的规格。

**两个调用点都要改签名，漏一个就编译不过**：

| 调用点 | 位置 | 传值 |
|---|---|---|
| 支付履约 `case ProductTypeGroup` | `service/vas/service.go:2490`（调用在 `:2513`） | `applyGroupProduct(c, *payment.Creator, props.GroupID, props.Duration*int(payment.Qyt), skuID)` —— `skuID` 从 props 里取（见下） |
| 礼品码 `case GiftCodeProductTypeGroup` | `service/vas/service.go:2267`（调用在 `:2275`） | `applyGroupProduct(c, userID, product.Group, days, "")` —— **礼品码没有 SKU 概念，固定传空串**，让它落进 §3.2.1 表格最后一行「`currentSku` 为空 → 降级顺延」 |

`skuID` 怎么传到 `case ProductTypeGroup`（`:2319`）？该分支的局部 props 也是匿名 struct（`:2324-2327`），只有 `GroupID / Duration / Name`。做法与 §2.4/§2.5 完全一致：**在 `Create:982` 之后把 `skuID` 合并进 props 的 JSON object**，再在 `fulfillPayment` 的 struct 里加一个 `SKUID string \`json:"sku_id"\`` 字段接住：

```go
// service/vas/service.go:992 附近，product 解析之后
merged := map[string]any{}
json.Unmarshal(props, &merged)             // 忽略空 props 的 err
merged["sku_id"] = skuID
props, _ = json.Marshal(merged)
```

> 为什么不用 `resolvedProduct.Extra` 字段：`resolvedProduct`（`:390-403`）**没有 `Extra`**，加字段要动结构体定义 + 所有构造点；而 props 本身是 `json.RawMessage` 透传链（`Create:982` → `payment_record` → `fulfillPayment` 反序列化），塞 key 是最小改动。`applyDurationSpec:510-515` 已经是这么改 `duration`/`time` 的，`applyPromotionPercents:530+` 也只读 `props["duration"]`、不校验多余 key，所以追加 key 不会破坏它。

### 3.3 数据透出：前端要判定，必须先拿到两个值

前端要判「同组同 SKU」还是「同组跨规格」，需要两个值：

| 值 | 现状 | 结论 |
|---|---|---|
| 当前组 ID（`group_users`） | **`/user/setting` 不返回**。`UserSettings`（`service/user/response.go:28`）只有 `GroupExpires`，`BuildUserSettings`（`:80`）也只收 `membershipExpiry` 一个参数 | **必须新增** |
| 当前订阅的 SKU ID | **不存在任何地方**（§1.2 已取证） | **必须新增列 + 新增字段** |

#### 3.3.1 数据库：`users` 加 `group_sku`

在 `EnsureVASColumns`（`inventory/pro_migrate.go:903`）的 `columns` 数组（`:917`）里加一行，与 §2.3 的容量包加列同机制，三方言自动 ALTER：

```go
{"users", "group_sku", "VARCHAR(64) NULL", "text NULL", "text NULL"},
```

`admin/user_pro.go`、`setting.go:147`（`cancelUserMembership` 前的读取）的 SELECT **不需要一起扩**（它们不消费这个字段）；退款侧原本也是手写 SELECT，现已统一改走 `vas.GetUserGroupExpiry`（`refund.go:216` → `inventory/refund.go:609`），扩这一处就同时覆盖了退款判定。真正需要改的只有两处：

- `loadGroupSubscription` 的 `SELECT group_users, group_expires, group_sku FROM users`（`service/vas/service.go:2694`，已完成）→ `applyGroupProduct` 经它读取，不再单独写 SQL；
- `/user/setting` 的装载链路 → 补 `group_users` + `group_sku`（见下）。

> ⚠️ **`group_sku` 是裸 SQL 列，不改 ent schema**。`ent/schema/user.go` 里只有 `field.Int("group_users")`（`:38`）与 `edge.From("group").Field("group_users")`（`:44-46`），**没有 `group_sku`**。因此在 `*ent.User` 上读不到这个字段，实施时**继续手写 `SELECT ... FROM users` 再 `rows.Scan`**（与 `applyGroupProduct:2694`、`setting.go:251` 现有写法一致），不要去改 ent schema 再跑 codegen —— 改了会连带生成 migration 与字段访问器，与 `EnsureVASColumns` 的加列机制冲突，属多余动作。

#### 3.3.2 API：`UserSettings` 加两个字段

| 结构 | 位置 | 新增字段 |
|---|---|---|
| `UserSettings`（后端） | `service/user/response.go:28` | `GroupUsers int \`json:"group_users,omitempty"\``、`GroupSKU string \`json:"group_sku,omitempty"\`` |
| `UserSettings`（前端） | `web/src/api/user.ts:136-146` | `group_expires`（`:136`）、`group_users?: number`（`:138`）、`group_sku?: string`（`:144`） |

`BuildUserSettings` 签名要加参数（现有 `membershipExpiry *time.Time`，再并一个当前组成员信息），调用点 `service/user/setting.go` 里 `cancelUserMembership` 之外的那个装载入口要同步传值。**注意 `omitempty` 会让 `group_sku` 为空串时不出现在 JSON 里**，前端一律用 `?? ""` 兜底，不要写成 `if (user.group_sku)`（空串与缺失对判定等价，但不能因为 undefined 就崩）。

#### 3.3.3 为什么不复用 `previous_group`

`previous_group` 记录的是「换组之前那个组」，语义是**组级回退点**，被 `cancelUserMembership`（`setting.go:173`）消费。同组换规格时组没变，往里写会污染取消会员的回退目标（回退到当前组 = 无效回退）。所以**必须独立加 `group_sku`**，不能借用 `previous_group` 的语义。

### 3.4 与「取消会员」的交互

`cancelUserMembership`（`service/user/setting.go:139`）会把 `group_expires = NULL` 并回退 `previous_group`。这个逻辑与换组不冲突，无需改动。但要注意两点：

1. 跨组切换写入的 `previous_group` 是**切换前那个组**，用户事后取消会员会回到那个组（且无到期时间）—— 现状即如此，本方案不改。
2. **`group_sku` 在取消会员时可以不清理**（保留最近一次购买的规格痕迹）。理由是判定入口是 `group_expires` 未到期，取消后 `group_expires` 为 NULL，判定直接短路为「无生效订阅 → 不弹框」。若为洁癖清理，也不影响功能，两种都可以，**推荐不清理**（少一处写入点）。
3. `service/vas/membership.go:111` 的自然过期任务（`SET group_users = ?, previous_group = NULL, group_expires = NULL`）同理，不动 `group_sku`。

## 4. 前端改造清单

| 文件 | 改动 |
|---|---|
| `web/src/component/Pages/Shop/PurchaseDialog.tsx` | ① 新增 props：`renewablePacks?: StoragePack[]`、`currentGroup?: number`、`currentGroupSku?: string`、`groupExpiresAt?: string`、`targetGroup?: number` ② storage 类型且 `renewablePacks` 非空时渲染「续费/新购」二选一 + 单选包列表 + 选中行内的时长下拉 ③ group 类型时按 §3.2.1 的 `isSameSubscription` 决定「立即续费」文案 vs「立即更换」文案 ④ `needConfirm` 为真时弹确认框（两种标题：换组 / 换规格），确认后 payload 带 `confirm_switch: true` ⑤ 捕获后端 `confirm_switch required` 错误码时自动打开确认框 ⑥ `createPayment` payload 仅在续费时补 `pack_mode: "renew"` + `pack_id`，新购叠加时两个字段都省略 |
| `web/src/component/Pages/Shop/Shop.tsx` | `openPurchase` 时把 `state.user.storage_packs` 按 `sku_id` 过滤后传入 `renewablePacks`；group 场景传入 `user.group_users`、`user.group_sku`、`user.group_expires` 与目标 `product.group` |
| `web/src/api/user.ts` | `UserSettings` 补 `group_users?: number`、`group_sku?: string` |
| `web/src/api/dashboard.ts` | `StoragePack` 补 `sku_id?: string`、`remain_days?: number`；`CreatePaymentService` 补 `pack_mode?: "renew"`、`pack_id?: number`、`confirm_switch?: boolean` |
| `web/src/component/Pages/Setting/StorageSetting.tsx` | 包列表内每条如果是续费来源，展示「已于 X 续费 N 天」的次要信息（可选，读 `renew_log` 摘要）；付款成功后重新 `getStoragePacks()` |
| i18n 文案 | 新增 key：`shop.renewMode`、`shop.newMode`、`shop.renewTarget`、`shop.renewSuccess`、`shop.switchGroupTitle`、`shop.switchGroupWarning`、**`shop.switchSkuTitle`、`shop.switchSkuWarning`、`shop.switchSkuConfirm`、`shop.renewButton`、`shop.switchButton`** 等，zh-CN / zh-TW / en 三份 |

> 前端判定时 `currentGroupSku` 为空串/undefined 一律视为「无法判定」→ `isSameSubscription` 为假但 `needConfirm` 也要为假（走降级顺延），不要让它误触发弹框。判定函数应写成显式的三分支（真续费 / 需确认 / 无法判定降级），不要用单个布尔表达式糊过去。

定价展示必须与服务端一致：`discountedSpecPrice(price, discount) = Math.round(price * d / 100)`，服务端 `(price*d+50)/100`。四舍五入方向已经对齐，**不要改成 `floor`**。

## 5. 退款兼容性（本次方案的核心约束）

### 5.1 新购容量包退款：不变

`revokeEntitlement` 找 `pack.PaymentID == payment.ID` 删包，新购包 `payment_id` 就是本单，逻辑完全不变。

### 5.2 续费订单退款：新增分支

续费订单**没有独立的包记录**（是 UPDATE 已有包），所以按 `payment_id` 找不到包。回滚逻辑：

在 `revokeEntitlement` 的 storage 分支前置一步：

```go
// 1. 先查这条 payment 是不是续费单
//    通过 ListStoragePacks 遍历 renew_log，找含 payment.ID 的条目的包
pack, entry := findRenewEntry(c, payment.ID)
if pack != nil && entry != nil {
    // 续费回滚：把这次续的天数倒扣回去
    return RenewStoragePackRollback(c, pack.ID, entry) // 内部：expire_at -= days，从 renew_log 移除该条
}
// 2. 否则走现有逻辑：按 payment_id 删包
```

`RenewStoragePackRollback` 也是事务 + 行锁：

```sql
-- 在事务内
UPDATE storage_packs SET expire_at = date_sub(expire_at, INTERVAL ? DAY), renew_log = ? WHERE id = ?
```

> 边界：如果续费后用户又新购了别的包、或者已经过了续费带来的那段时间，倒扣后 `expire_at` 可能在过去 —— 这时包自然过期，与 `RefundGroupDays` 的行为一致（`RefundGroupDays` 也是减天数，减到过去就回退到 `previous_group`）。容量包没有 `previous_group` 概念，直接躺平过期即可，**不需要额外处理**。

### 5.3 为什么不影响 `cancel_storage` 开关

`cfg.CancelStorage` 是「是否允许用户自助退款容量包」的开关，续费单同样受它控制，语义一致，无需新增开关。

### 5.4 换组 / 换规格后退款：直接判定不可退（已实现）

「同组换规格」这条购买分支带出来的问题：`applyGroupProduct` 的 `switch_sku` 分支会**重置 `group_expires`**（把旧时长冲掉、只留新规格的时长），但它**不改 `group_users`**。所以只比对组 id 抓不到它。

`RefundGroupDays`（`inventory/refund.go:498`）的回滚动作是纯粹的**天数减法**：

```go
newExpire := expire.Time.AddDate(0, 0, -days)
```

它既不知道「这次购买把 `group_expires` 冲掉了」，也不知道「`group_sku` 从 A 变成了 B」。如果放任这类订单走退款，实际会发生：

- 冲掉的旧时长**回不来**（已被 `switch_sku` 覆盖），但 `RefundGroupDays` 仍按天数扣减新规格的时长；
- 结果是买家「钱退回来了 + 旧时长的损失由新规格时长承担」，即**用别人的时长退自己的钱**，方向对买家有利 → **构成套利**。

**因此最终采用方案 A：在 `estimate` 阶段就把这类订单判为不合格（`Eligible: false`），不进入退款流程。**

两个 reason 常量（`service/refund/refund.go:148` / `:154`）：

```go
// 换组：买家已经换到别的组，本单授予的天数无法回收
const reasonGroupSwitched = "the buyer has already switched to another group, this order's days cannot be revoked"

// 换规格：switch_sku 同样会重置 group_expires，只比组 id 看不见它
const reasonSpecSwitched = "the buyer has already switched to another spec of this group, this order's days cannot be revoked"
```

`estimate` 的会员分支做**双重拦截**，顺序不能反（组不同优先于规格不同）：

```go
case productTypeGroup:
    currentGroup, groupExpire, currentSKU, err := vas.GetUserGroupExpiry(c, userID)
    if err == nil {
        if granted := EntitlementGroupID(p); granted > 0 && currentGroup > 0 && currentGroup != granted {
            return &RefundCalculation{ ..., Eligible: false, Reason: reasonGroupSwitched }
        }
        if granted := EntitlementSKU(p); granted != "" && currentSKU != "" && granted != currentSKU {
            return &RefundCalculation{ ..., Eligible: false, Reason: reasonSpecSwitched }
        }
        expire = groupExpire
    }
```

**两处 `> 0` / `!= ""` 的双非零判定是刻意的**：组 id `0` 表示「无组」、SKU `""` 表示「历史订单没记录规格」，这两种情况都视为**无法比对**，放行而不是误拒——否则所有升级前的历史订单都会变成不可退。

`AdminResolveRefundService.Resolve` 在审批处**再复核一次**同样两个 reason（`refund.go:876-880`），防止「提交时合格、审批时已换组」的时间窗：

```go
if calc := estimate(c, cfg, payment, owner.ID, now); !calc.Eligible && calc.Reason == reasonGroupSwitched {
    return serviceError(ErrOrderNotRefundable, "This order can no longer be refunded: the buyer switched to another group")
} else if !calc.Eligible && calc.Reason == reasonSpecSwitched {
    return serviceError(ErrOrderNotRefundable, "This order can no longer be refunded: the buyer switched to another spec of the same group")
}
```

前端把这套 reason 原文当 i18n key 用（`t("application:refund.reason." + order.calc_reason, { defaultValue: order.calc_reason })`），三份 `application.json` 各补了 `reasonSpecSwitched` 的中英文案。**改 reason 字符串必须同步改三份 locale**，否则界面会退回显示英文长句。

> 被否决的方案 B：记录 `previous_group_expires`、退款时回滚。否决理由：需要给 `users` 表再加一列，且 `switch_sku` / `switch_group` / 续费三条路径都要维护它，状态机复杂度远超收益。
>
> 附带收益：`switch_sku` 把 `previous_group` 写成当前组（§3.2.4 要点 1），所以即使 `RefundGroupDays` 真的被执行到，`fallback = previous_group` 也等于当前组，结果是「组不变、`group_expires` 清空」——不会跳到无关旧组。
>
> 同理，**容量包续费不允许改规格**（§2.1.1 filter 条件 4 已限定必须同规格），所以容量包不存在这个问题——这也是「一次只能续费一个包」决策带来的额外收益。

## 6. 实施顺序

1. **后端 - 数据层**：`storage_packs` 加 `sku_id` / `renew_log`、`users` 加 `group_sku`（`EnsureVASColumns` 三行）；`StoragePack`（`inventory/vas.go:58`）补 `SKUID`（`:67`）/ `RenewLog`（`:71`）、`CreateStoragePackArgs`（`inventory/user.go:151`）补 `SKUID`；`scanStoragePack`（`:937`）的 SELECT 与 `Scan` 按列序补列（已同步）；**`VASClient` 接口（`inventory/vas.go:202`）加 `GetStoragePackByID`（`:354`）/ `RenewStoragePack`（`:239`）/ `RenewStoragePackRollback`（`:242`）三个方法声明**（已就位，注意单查方法名是 `GetStoragePackByID` 而非 `GetStoragePack`）。
2. **后端 - 续费履约**：`RenewStoragePack`（事务 + `FOR UPDATE`）+ `case ProductTypeStorage`（`:2379`，struct 在 `:2380-2387`）的 props struct 加 `RenewPackID` 与续费短路；`Create` 的 storage 分支 `pack_mode` 四道校验 + `props` 合并 `renew_pack_id`；`StoragePackResponse`（`service/vas/service.go:204`）、`user.StoragePack`（`service/user/response.go:52`）补 `SKUID` / `RemainDays`，**并在 `setting.go:393-402` 的手工拷贝循环里同步补两行**（漏了则 `/user/setting` 永远不返回 `sku_id`，前端门控恒为假）。
3. **后端 - 组套餐**：`applyGroupProduct` 加 `skuID` 参数（**`days <= 0` 短路保持在最前**）+ `renew` / `switch_sku` / `switch_group` 三路分支 + 四条路径都写 `group_sku`；**两个调用点都要改** —— `case ProductTypeGroup`（`:2334`）传真实 `skuID`、礼品码 `case GiftCodeProductTypeGroup`（`:2140`）传 `""`；`Create` 的 group 分支把 `sku_id` 合并进 props；`Create` 的 `confirm_switch` 判定反转（先判有无生效订阅、再判是否同 SKU）；`UserSettings` / `BuildUserSettings` 透出 `group_users` / `group_sku`。
4. **后端 - 退款**：`revokeEntitlement` 加续费回滚分支 + `RenewStoragePackRollback`；`estimate` 加「换组 / 换规格」双重拦截（`reasonGroupSwitched` / `reasonSpecSwitched`，见 §5.4），`Resolve` 审批处复核同一对 reason；`EntitlementDays` 乘 `payment.Qyt`（否则多份订单按单份算剩余天数）。
5. **前端**：`PurchaseDialog` 双模式 UI（容量包前置门控 + group 三分支判定 + 两套确认弹窗）→ `Shop.tsx` 传参 → i18n 三语。
6. **回归六条链路**：① 新购容量包 ② 续费容量包 ③ 续费后立即退款 ④ 跨组切换 ⑤ 同组同 SKU 续费（不弹框、顺延）⑥ **同组不同 SKU 切换（弹框、覆盖不叠加）**。

> 第 3 步与前四步**有先后依赖**：`users.group_sku` 必须在 `applyGroupProduct` 改造前加好，否则新代码 `SELECT group_sku` 会直接报列不存在。建议 1 → 3（组套餐）连做，先让组套餐链路完整可用，再做 2（容量包续费），最后统一做 4（退款）—— 因为退款要同时覆盖两条链路，放在最后一次性验证更省事。

## 7. 已确认结论（2026-12-06 用户拍板）

> 本节只记录「结论」，不重复推导。判定口径与实现位置的单一事实源是 §0.4 七项决策表 + §0.5 语义分叉表 + §2.1.1 / §2.4，此处仅作索引，便于实施时逐条对照。

| # | 议题 | 结论 | 落地点 |
|---|---|---|---|
| 1 | 存量老包无 `sku_id` 能否续费 | **不可续费**，只能新购叠加。不写回填脚本（按 `name`+`size` 猜规格会猜错，导致跨规格续费，风险不可控） | §2.1.1 filter 条件 1 |
| 2 | 已过期同规格包能否续费 | **不可续费**。续费语义是「提前续」，过期应重新购买；若允许等于「复活」包，还要额外处理 `active_since` | §2.1.1 filter 条件 3、§2.4 校验 ② |
| 3 | 永久包（`expire_at IS NULL`） | **隐藏续费入口**，不进候选列表 | §2.1.1 filter 条件 2、§2.4 校验 ② |
| 4 | 续费时长是否单独配置 | **不单独配置**，续费与新购共用同一套 `durationSpecs`。省掉 SKU 级的「续费 spec 子集」配置项 | §2.1.2 时长下拉复用 `specsMode` |
| 5 | `confirm_switch` 后端校验 | **做**。多查一次当前组与到期时间（数据已在手，成本低），让绕过前端的直调请求也被拦住 | §3.2.3 校验代码块 |
| 6 | 续费单在后台如何标识 | **只在订单名后缀「· 续费」**（拼在 `product.SpecLabel` 后）。`payments` 表**不加标记位**、退款页**不做独立筛选**，避免为标识而扩表 | §2.2、§4 前端清单 |
| 7 | 同组不同 SKU 如何判定 | **加 `users.group_sku` 列**记录当前订阅来源 SKU；存量 NULL 降级为不弹框（维持顺延）并在本次购买回写；不猜历史规格 | §0.5 语义分叉表、§3.2.1 判定、§3.3.1 加列 |

### 7.1 由此收敛出的硬性前置条件（用户追加）

「续费已有容量包 / 新购叠加」这个二选一**只在用户确实持有未到期容量包时才渲染**。一个都没有 → 整块不出现，弹窗与 v4.21.88 视觉完全一致，payload 不带 `pack_mode` / `pack_id`。

判定为四条件 AND（缺一不可）：有 `sku_id`、非永久、未过期、同本次购买的规格。完整代码与 6 行边界情形对照表见 **§2.1.1**。要点重申：

- **前端门控管体验**（不给用户看无意义选项），**服务端四道校验管安全**（防绕过），二者必须一一对应，不能只做一边。
- 服务端拒绝时的错误文案已固定，见 §2.4：`storage pack is permanent or expired, cannot renew` / `storage pack does not match this product` / `duration spec required to renew`。

---

**下一步**：按 §6 的六步顺序开始编码。按约定，**没有你的「打包」指令我不会提交、不会打 tag**。

> v4 相对 v3 的净增量（便于快速回顾）：① 新增 §0.5 语义分叉三行表；② 新增决策 7（`users.group_sku`）；③ §1.2 补取证；④ §3.2 判定方向从「组不同」反转为「不是同一份订阅」+ `applyGroupProduct` 三路分支；⑤ 新增 §3.3 数据透出（加列 + 双字段 API）；⑥ 新增 §5.4 换组/换规格订单不可退（方案 A，含双重拦截与审批复核）；⑦ §6 第 3 步扩容、回归扩到六条；⑧ §7 加第 7 行。
