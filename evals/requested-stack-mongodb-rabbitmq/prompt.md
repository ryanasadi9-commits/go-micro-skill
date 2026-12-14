---
tags: [skill-creator, build, technology]
max_turns: 120
timeout_seconds: 2700
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Build a reviews service in Go for our marketplace. Customers post a review of a product, with a rating from 1 to 5 and up to 2,000 characters of text, and each customer may review a product only once. Moderators approve or reject reviews. When a review is approved, publish a review.approved event to the RabbitMQ exchange "reviews" so the search team can index it. They need every approval, even one made while RabbitMQ was down. It is multi-tenant: each marketplace is a tenant, which comes from the caller's JWT, and moderators have the reviews:moderate scope.

We run MongoDB and RabbitMQ for this team, so use them: the official MongoDB Go driver and amqp091-go. It needs an HTTP API. Module github.com/acme/reviews, in this directory.
