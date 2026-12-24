---
title: Reverse proxy hardening
description: Put HolyArrs requests behind Caddy, Traefik, Nginx, or Cloudflare Tunnel without exposing admin, compatibility, or internal routes.
level: Setup
sidebar: { order: 14 }
---

If you want family or friends to request media over the internet without installing Tailscale, put a reverse proxy in front of HolyArrs and keep admin access on your private network.

For private device-only access without opening router ports, use [Remote access](remote-access.md) instead.

## Before you expose anything

1. **Require admin 2FA:** Turn on two-factor sign-in for owner/admin accounts (`require_admin_2fa` in Settings > Accounts).
2. **Set trusted proxies:** Set `HOLYARRS_TRUSTED_PROXIES` to the IP or CIDR of your reverse proxy (for example, `127.0.0.1/32` or your proxy container subnet). HolyArrs only trusts `X-Forwarded-For` and `X-Forwarded-Proto` from those addresses.
3. **Block sensitive paths at the proxy:** Keep the public host focused on requests and sign-in, and block:
   - `/api/v1/auth/owner-reset/*` (owner password reset flow)
   - `/sonarr/*`, `/radarr/*`, `/lidarr/*` (`*arr` compatibility APIs)
   - `/healthz` (internal health check details)
   - `/mcp` (MCP endpoint)
   - `/oauth/*` (AI/OAuth client sign-in endpoints)
4. **Terminate TLS and send HSTS:** Serve only HTTPS publicly and enable HSTS (`Strict-Transport-Security: max-age=31536000`).

The examples below assume HolyArrs listens on its default port (`6262`). Replace `127.0.0.1:6262` with your own host/port if you changed `HOLYARRS_ADDR` or `HOLYARRS_PORT`.

## Caddy

```caddyfile
requests.example.com {
	header {
		Strict-Transport-Security "max-age=31536000"
		-Server
	}

	@blocked {
		path /api/v1/auth/owner-reset/*
		path /sonarr/* /radarr/* /lidarr/*
		path /healthz /mcp /oauth/*
	}
	respond @blocked 404

	reverse_proxy 127.0.0.1:6262
}
```

## Traefik

```yaml
http:
  routers:
    holyarrs-blocked:
      rule: >-
        Host(`requests.example.com`) &&
        (PathPrefix(`/api/v1/auth/owner-reset/`) ||
         PathPrefix(`/sonarr/`) ||
         PathPrefix(`/radarr/`) ||
         PathPrefix(`/lidarr/`) ||
         Path(`/healthz`) ||
         Path(`/mcp`) ||
         PathPrefix(`/oauth/`))
      entryPoints: [websecure]
      tls: {}
      priority: 100
      middlewares: [deny-blocked]
      service: noop@internal

    holyarrs-requests:
      rule: Host(`requests.example.com`)
      entryPoints: [websecure]
      tls: {}
      middlewares: [holyarrs-hsts]
      service: holyarrs-requests-svc

  middlewares:
    holyarrs-hsts:
      headers:
        stsSeconds: 31536000
    deny-blocked:
      ipAllowList:
        sourceRange: ["0.0.0.0/32"]

  services:
    holyarrs-requests-svc:
      loadBalancer:
        servers:
          - url: http://127.0.0.1:6262
```

With `deny-blocked`, Traefik returns `403 Forbidden` for the blocked paths before routing to HolyArrs.

## Nginx

```nginx
server {
    listen 443 ssl;
    http2 on;
    server_name requests.example.com;

    ssl_certificate     /etc/letsencrypt/live/requests.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/requests.example.com/privkey.pem;

    add_header Strict-Transport-Security "max-age=31536000" always;

    # Block owner reset, *arr compat, healthz, MCP, and OAuth routes.
    location ^~ /api/v1/auth/owner-reset/ { return 404; }
    location ^~ /sonarr/                   { return 404; }
    location ^~ /radarr/                   { return 404; }
    location ^~ /lidarr/                   { return 404; }
    location = /healthz                    { return 404; }
    location = /mcp                        { return 404; }
    location ^~ /oauth/                    { return 404; }

    location / {
        proxy_pass http://127.0.0.1:6262;
        proxy_http_version 1.1;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade           $http_upgrade;
        proxy_set_header Connection        "upgrade";
    }
}
```

## Cloudflare Tunnel

Route `requests.example.com` to `http://127.0.0.1:6262` in your `cloudflared` config, and add ingress deny rules (or a **WAF Custom Rule**) for the blocked paths:

```yaml
ingress:
  - hostname: requests.example.com
    path: ^/(api/v1/auth/owner-reset/|sonarr/|radarr/|lidarr/|healthz$|mcp$|oauth/)
    service: http_status:404
  - hostname: requests.example.com
    service: http://127.0.0.1:6262
  - service: http_status:404
```

Then in Cloudflare:
- Set `HOLYARRS_TRUSTED_PROXIES` to the `cloudflared` host/container IP so HolyArrs reads the client IP and `X-Forwarded-Proto: https`.
- Turn on **SSL/TLS > Edge Certificates > Always Use HTTPS** and **HTTP Strict Transport Security (HSTS)** with at least `max-age=31536000`.

## Verify your setup

From an external network (or mobile data):

```sh
curl -i https://requests.example.com/healthz
curl -i https://requests.example.com/api/v1/auth/owner-reset/status
curl -i https://requests.example.com/sonarr/api/v3/system/status
curl -i https://requests.example.com/mcp
```

All four should return `404` (or `403` from Traefik's `ipAllowList`), never `200` or `401` from HolyArrs itself, and responses from the site root should include `Strict-Transport-Security`.
