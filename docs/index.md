---
layout: default
title: 
nav_order: 1
has_children: false 
---

# 简介 & 规划

## 字典

| 资源                 | 名称                 | 描述 |
| -------------------- | -------------------- | ---- |
| 成员(一般)           | member               |      |
| 成员((一般)(未激活)  | member_not_activated |     |
| 成员(管理员)         | admin                |      |
| 成员(管理员)(未激活) | admin_not_activated  |  激活后成为管理员   |
| 成员(封存)           | member_archived      |  无写权限    |
| 维修事件             | event                |      |
| 报修人员             | client               |      |
| 维修事件创建         | create               |      |
| 维修事件放弃         | drop                 |      |
| 维修事件接受         | accept               |      |
| 维修事件提交审核     | commit               |      |
| 维修事件审核通过     | close                |      |
| 维修事件审核退回     | reject               |      |
| 维修事件指派         | assign               |      |
|                      |                      |      |

## 接口文档

- [用户与成员](api/member.md)
- [维修工单](api/event.md)
- [报修人员](api/client.md)
- [可见范围](field-visibility.md)
- [升级与回滚](user-identity.md)
- [MCP](mcp.md)

在项目根目录运行 `go run ./cmd/openapi > saturday-openapi.json` 生成当前版本的请求与响应定义。
