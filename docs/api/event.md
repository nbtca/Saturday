---
layout: default
title: 事件
parent: API
nav_order: 2
---

# 维修工单

REST 路径中的 EventId 可以使用工单编号或工单 UUID。响应中的 number 与 eventId 都是原工单编号。MCP 仍使用数字 eventId。

| 请求 | 用途 |
| --- | --- |
| GET /events | 按 status、assigneeId、offset、limit、order 查询公开摘要。assigneeId 是用户 UUID |
| GET /events/{EventId} | 查看公开摘要和时间线。登录后使用 isOwner、isAssignee 和 availableActions 判断当前操作 |
| GET /events/{EventId}/contact | 报修人或处于 accepted、committed 状态的当前维修人员可读取首选联系方式，响应仅含 channel 和 value |
| GET /member/events | 查看本人承接的维修 |
| GET /member/events/{EventId} · GET /client/events/{EventId} | 报修人、当前维修人员或具有权限的管理员查看详情 |
| POST /member/events/{EventId}/accept | 在职成员接单，open → accepted |
| DELETE /member/events/{EventId}/accept | 当前维修人员放弃，accepted → open |
| POST /member/events/{EventId}/commit | 当前维修人员提交，accepted → committed |
| PATCH /member/events/{EventId}/commit | 当前维修人员修改已提交的报告 |
| POST /member/events/{EventId}/photos · DELETE /member/events/{EventId}/photos/{PhotoId} | 当前维修人员或管理员管理维修照片 |
| DELETE /events/{EventId}/commit | 管理员退回，committed → accepted |
| POST /events/{EventId}/close | 管理员审核通过，committed → closed |
| DELETE /admin/events/{EventId} · POST /admin/events/{EventId}/restore | 管理员隐藏或恢复工单，保留历史记录 |
| GET /events/xlsx | 管理员导出工单及工时，按用户 UUID 汇总 |

公开摘要中的 assignee 和 closedBy 仅展示公开成员名片。字段为空不代表可以接单。管理员身份本身不提供联系权限。公开时间线不包含备注、联系方式或操作人 ID。

参见[报修接口](client.md)、[字段权限](../field-visibility.md)和 [OpenAPI 生成方法](../index.md)。
