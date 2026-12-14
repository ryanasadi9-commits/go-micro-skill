---
tags: [skill-creator, build, patterns]
max_turns: 120
timeout_seconds: 2700
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Our checkout needs shipping quotes. Build a Go service that takes a parcel (weight in grams, length, width and height in millimeters, and origin and destination postcodes in NL, BE or DE), asks our three carriers for rates, and returns the quotes it got, cheapest first. All three carrier APIs are JSON over HTTPS, with an API key in a header:

- ParcelOne: POST /v2/rates with {"weight_g", "l_mm", "w_mm", "h_mm", "from", "to"}, answering {"rates": [{"service", "price_eurocent", "days"}]}.
- QuickShip: GET /quote?kg=<kilograms, decimal>&dims=<LxWxH in cm>&from=&to=, answering {"quote": {"amount": "12.50", "currency": "EUR", "eta_days": 2}}.
- BikeCourier, for deliveries within one city only: POST /api/price with {"distance_km", "weight_kg"}, answering {"price_cents": 950}. It needs the distance, which our internal geo service gives: GET /distance?from=&to=, answering {"km": 3.2, "same_city": true}.

Checkout must get an answer within 1.5 seconds even when a carrier is slow, and QuickShip sometimes hangs for 30 seconds during its deploys. We add a carrier every few months. Checkout calls this service over HTTP. Module github.com/acme/shiprates, in this directory.
