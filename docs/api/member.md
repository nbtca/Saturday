---
layout: default
title: 成员
parent: API
nav_order: 1
---

# 用户与成员

用户以 `userId`（UUID）标识。学号只用于登记和核验，请勿将学号放入网址、昵称、头像地址或个人简介中。

| 请求 | 权限与用途 |
| --- | --- |
| GET /me · PATCH /me | 登录后读取或修改自己的 alias、avatar 和 bio |
| GET /members · GET /members/{userId} | 读取当前访问者可见的成员名片。列表支持 offset 和 limit |
| GET /member | 本人查看成员资料，包括 studentId、name、section、phone、qq |
| PATCH /member | 本人修改 visibility、phone 或 qq。空字符串可清除联系方式 |
| GET /member/notification-preferences · PUT /member/notification-preferences | 本人读取或替换通知偏好，允许全部关闭 |
| POST /member-invitations | 管理员通过已验证账号发送邀请 |
| PUT /member-invitations/accept | 使用受邀邮箱登录，在请求体中提交 invitation、studentId、name、section，成功返回 204 |
| POST /members | 管理员为已有用户建立待激活档案，请求体包含 userId、studentId、name、section、role |
| GET /members/full | 管理员查看完整档案 |
| PATCH /members/{userId} | 管理员更新姓名、班级、角色或入会年份 |
| DELETE /members/{userId} · POST /members/{userId}/restore | 另一位管理员停用或恢复成员资格。有进行中的维修时停用返回 409 |

名片仅包含 userId、alias、avatar、bio、role 以及可选的 joinYear。新成员默认 private，仅本人和管理员可见。members 对在职成员开放，public 对所有人开放。未激活和已停用的成员不会出现在名录中。停用成员资格不影响本人报修。

使用 `Authorization` 传递登录凭据。请求示例及字段约束以 [OpenAPI](../index.md) 为准。详见[字段权限](../field-visibility.md)。
