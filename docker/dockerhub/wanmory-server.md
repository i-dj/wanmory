# Wanmory

Open-source, self-hosted AI photo library. Back up your phone, find photos by face, place or a few words, and share albums with family, while every photo and every AI result stays on your own NAS or home server. No cloud, no subscription.

[Website](https://wanmory.com) · [Documentation](https://wanmory.com/docs/) · [Live demo](https://demo.wanmory.com) · [GitHub](https://github.com/yuzbit/wanmory) · [简体中文](https://github.com/yuzbit/wanmory/blob/main/README.zh-CN.md)

![Wanmory, library view with AI picks](https://raw.githubusercontent.com/yuzbit/wanmory/main/docs/screenshot-en.jpg)

- **Face recognition**: people are grouped automatically. Name them once.
- **Search in plain words**: "sunset at the beach" finds it (Chinese-CLIP), and text inside photos is searchable too.
- **Timeline, map, memories**: On This Day, a footprint map, categories, and cleanup of bursts and duplicates.
- **Albums and sharing**: smart albums, several accounts with their own uploads, private albums.
- **Import in place**: mount the photo folders you already have, read-only if you like. Nothing is copied or moved.
- **Local AI**: runs on the CPU (amd64 and arm64), or on a Mac or GPU machine on your network.

## Images

| Image | What it is |
| --- | --- |
| `yuzbit/wanmory-server` | The web app and API (this image) |
| `yuzbit/wanmory-ml` | The AI service: faces, search and OCR. Models are downloaded on demand from Settings |
| `pgvector/pgvector:pg17` | The database |

Tags: `latest` and each version, such as `0.7.3`. The same images are on `ghcr.io/yuzbit`.

## Quick start

You need Docker with Docker Compose, and at least 2 GB of memory (4 GB or more for AI).

The easiest way is the installer, which asks a few questions and starts everything:

```bash
curl -fsSL https://wanmory.com/install.sh | bash
```

Or put this `docker-compose.yml` in a folder of its own:

```yaml
services:
  postgres:
    image: pgvector/pgvector:pg17
    environment:
      POSTGRES_USER: wanmory
      POSTGRES_PASSWORD: ${WANMORY_DB_PASSWORD:-wanmory}
      POSTGRES_DB: wanmory
    volumes:
      # Use a local disk; network shares (SMB/NFS) can corrupt the database
      - pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD", "pg_isready", "-U", "wanmory", "-d", "wanmory"]
      interval: 5s
      timeout: 3s
      retries: 20
    restart: unless-stopped

  server:
    image: yuzbit/wanmory-server:latest
    environment:
      DATABASE_URL: postgres://wanmory:${WANMORY_DB_PASSWORD:-wanmory}@postgres:5432/wanmory
      WANMORY_ML_URL: http://ml:3003
      TZ: Asia/Shanghai
    ports:
      - "8080:8080"
    volumes:
      - ./data:/data
      # Photo folders you already have, scanned every 15 minutes; :ro keeps them read-only
      # - /mnt/nas/photos:/photos/nas:ro
    depends_on:
      postgres:
        condition: service_healthy
    restart: unless-stopped

  ml:
    image: yuzbit/wanmory-ml:latest
    volumes:
      - ./models:/models
    environment:
      WANMORY_MODEL_DIR: /models
      WANMORY_AUTO_DOWNLOAD: "0" # models are downloaded from Settings
    restart: unless-stopped

volumes:
  pgdata:
```

Set a database password once, before the first start, then start it:

```bash
echo "WANMORY_DB_PASSWORD=$(openssl rand -hex 16)" > .env
docker compose up -d
```

Then:

1. Open `http://<server-ip>:8080` and create the admin account.
2. In **Settings → How AI runs**, download the models for your machine. Face recognition and search start once they are in place.
3. Upload photos, or mount the folders you already have under `/photos`.

The [full Compose file](https://github.com/yuzbit/wanmory/blob/main/docker/docker-compose.yml) also announces `wanmory.local` on your network.

## Update

```bash
docker compose pull && docker compose up -d
```

Photos, the database, settings and models are kept, and the database is upgraded on start.

## Folders and ports

| In the container | What it holds |
| --- | --- |
| `/data` | Uploaded originals, thumbnails and previews |
| `/photos/...` | Photo folders you mount, imported in place |
| `8080` | The web page |

## On YesNAS

[YesNAS](https://www.yesnas.com) installs Wanmory as AI Photos from its App Store, with sign-in through YesNAS, so there is nothing to set up by hand.

## License

[AGPL-3.0](https://github.com/yuzbit/wanmory/blob/main/LICENSE)
