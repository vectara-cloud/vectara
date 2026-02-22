# VECTARA deploy conventions

## Layout

- `/srv/vectara/site` static site source content
- `/srv/vectara/apps/api`
- `/srv/vectara/apps/beta`

Per app:

- `.env` runtime variables
- `compose/docker-compose.yml`
- `compose/Dockerfile`
- `app/` application source (replace with git repo checkout)
- `data/` persistent writable data
- `logs/` bind-mounted logs

## Deploy commands

```bash
/srv/vectara/scripts/deploy-site.sh
/srv/vectara/scripts/deploy-api.sh
/srv/vectara/scripts/deploy-beta.sh
```

Or all:

```bash
/srv/vectara/scripts/deploy-all.sh
```

If `app/` is a git repo, scripts do `fetch + checkout + pull --ff-only` before compose.

## Optional systemd units

Copy and enable:

```bash
cp /srv/vectara/ops/systemd/vectara-api.service /etc/systemd/system/
cp /srv/vectara/ops/systemd/vectara-beta.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now vectara-api.service vectara-beta.service
```

## Nginx tuned config template

- Template path: `/srv/vectara/ops/nginx/vectara.conf`
- Current live file: `/etc/nginx/sites-available/vectara`

Apply safely:

```bash
cp /etc/nginx/sites-available/vectara /etc/nginx/sites-available/vectara.bak.$(date +%F-%H%M%S)
cp /srv/vectara/ops/nginx/vectara.conf /etc/nginx/sites-available/vectara
nginx -t && systemctl reload nginx
```
