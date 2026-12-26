---
layout: default
title: 报修人员
parent: API
nav_order: 3
---

# 报修人员

同一个账号可以同时是报修人和维修成员。报修权限根据登录账号与工单的归属关系判定。用户无需提供数字客户编号。

- 微信登录使用 `POST /clients/token/wechat`，在请求体中提交 code。
- Logto 登录使用 `POST /clients/token/logto`，在 Authorization 请求头中提交凭据。
- 使用 `GET /client/events` 查看本人报修，使用 `GET /client/events/{EventId}` 查看详情。
- 使用 `POST /client/event` 报修。填写机型、问题和联系信息时，请把电话、QQ 等信息仅写入专用字段。机型和问题描述会公开。
- 对于仍为 open 的本人工单，使用 `PATCH /client/events/{EventId}` 修改，或使用 `DELETE /client/events/{EventId}` 取消。

联系方式需通过[工单联系接口](event.md)单独获取。账号关联信息、微信 OpenID 和报修人 UUID 不会随工单返回。
