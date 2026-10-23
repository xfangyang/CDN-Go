# M3-09 分层配置实现契约

依据唯一总体规格 §9.16.3（U-047）、§9.16.4（U-048）及 R-CFG-01。字段类型、范围和默认值以总体规格字段表为准；共享实现位于 `backend/pkg/nginxsetting`、`backend/pkg/resourcelimit`，主控和 Agent 使用同一 Nginx 校验器。

## 保存和解析

管理接口 `GET/PUT /api/admin/v1/scoped-settings/{category}/{scope}/{scope_id}` 支持 NGINX、ERROR_PAGE、RESOURCE。Nginx/错误页按 GLOBAL→AREA→NODE 解析；资源只允许 GLOBAL→AREA。GLOBAL 的 scope_id 为 0，其余必须指向现存区域/节点。查询返回当前层显式值、最终值、每个叶子的来源和字段元数据；未创建的覆盖 revision 为 0。

更新必须携带 revision 与 `values_json` FieldMask；valuesJson 为严格 JSON 对象。只替换提供的叶子，嵌套对象按叶子合并，数组整体替换；removePaths 显式移除叶子覆盖。null、重复 JSON 键、未知字段、非法类型/范围、同一叶子同时赋值和删除均拒绝。false、允许的 0、空数组及错误页空串保留 presence。错误页空串明确恢复内嵌默认，删除才继承；HTML 不进入 Nginx 指令，预览使用无权限 sandbox 和 CSP。

`cdn_scoped_setting`、`cdn_resource_limit` 持久化显式覆盖与 revision。写入复用节点 inventory 锁和授权事务检查；并发旧 revision 拒绝。NGINX/ERROR_PAGE 更新在同一事务写一条 outbox，覆盖受影响节点；全局/区域改动检查受影响的最终 Nginx 组合，防止连接数超过文件句柄限制。资源配置不触发节点发布，其实际消费按既定 M5–M8 任务接入。

## 旧节点入口

NGINX/NODE 是缓存与日志字段的权威来源，旧 `cdn_node.cache_dir/cache_max_size/log_dir` 是兼容投影。两个入口在同一事务同步投影、覆盖 revision、节点 revision，并只写一条 outbox。缓存大小对应 `proxy_cache_max_size`，单位为 bytes；旧接口带 FieldMask 的 null/空路径及 null 大小表示清除。新接口仅允许 removePaths 清除。

0015 迁移先严格校验全部旧数据，再导入非空合法值；空路径归一为未设置。非法路径、0 大小、非 MiB 整数或越界值使整次迁移回滚，历史及新表均不推进。节点迁移区域保留 NODE 显式覆盖，并按新区域重新解析。

## 发布与安全边界

配置构建读取同一事务快照中的分层值，复用签名配置包、两秒合并、下载、Agent 原子切换与回退流程。出现 Nginx 显式覆盖时要求 Agent 声明 `nginx-settings-v1`，旧 Agent 不能静默忽略字段。错误页探针比对实际生效页面，包含 request_id 替换，不依赖固定默认文案或 4 KiB 截断。

Nginx 字段均经类型和字符白名单校验后渲染；没有自由指令入口。缓存目录在版本目录之外，逐层拒绝符号链接及可被组/其他用户写入的目录，新建父目录允许 worker 穿越。实际语法检查、重载和页面探针失败时沿用 M3-04 回退。

`cdn:config:view/manage` 纳入既有业务权限矩阵：super_admin/operator 可写，viewer 可读，finance/customer 无设施配置入口。写入受 HTTP、service、repository 授权只读防线约束。

资源函数提供已确认的关联数量上限、跨区域取严、UTC 日键、目标/IP 去重、端口归并和禁止优先等契约；本任务不声称已有尚未交付的网站、套餐、刷新预热或日志清理消费方。
