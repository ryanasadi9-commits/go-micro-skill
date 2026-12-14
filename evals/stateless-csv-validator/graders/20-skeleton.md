---
type: regex
pattern: '^(?=[\s\S]*\bcmd/[^/\n]+/main\.go$)(?=[\s\S]*\binternal/application/[^/\n]+\.go$)(?=[\s\S]*\binternal/port/inbound/[^\n]+\.go$)(?=[\s\S]*\binternal/service/[^/\n]+\.go$)(?=[\s\S]*\binternal/domain/[^/\n]+\.go$)(?=[\s\S]*\binternal/adapter/inbound/[^/\n]+/[^/\n]+\.go$)'
flags: m
target: files
---

The files created include the skill's skeleton: cmd/<binary>/main.go, internal/application, internal/port/inbound, internal/service, internal/domain and an inbound adapter package under internal/adapter/inbound.
