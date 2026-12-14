---
tags: [skill-creator, build, technology]
max_turns: 100
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

We want to receive webhooks from our Git hosting provider on AWS Lambda, behind API Gateway (HTTP API, payload format 2.0). The provider signs each delivery with an X-Signature-256 header, "sha256=" followed by the hex HMAC-SHA256 of the raw body under our webhook secret, and gives each delivery a unique X-Delivery-ID, which it reuses when it retries. For push events to a repository's default branch, put a build request {repo, commit_sha, delivery_id} on our SQS queue "builds"; acknowledge every other event with a 202 and do nothing. The webhook secret is in AWS Secrets Manager. Please write it in Go with aws-lambda-go and the AWS SDK for Go v2, module github.com/acme/hooks, in this directory.
