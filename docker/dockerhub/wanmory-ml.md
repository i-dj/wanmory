# Wanmory AI service

The AI service of [Wanmory](https://wanmory.com), the open-source, self-hosted AI photo library. It finds and recognizes faces, powers search in plain words (Chinese-CLIP) and reads text in photos (OCR). It keeps no data of its own: Wanmory sends it preview images and stores the results.

[Website](https://wanmory.com) · [Documentation](https://wanmory.com/docs/) · [Live demo](https://demo.wanmory.com) · [GitHub](https://github.com/yuzbit/wanmory)

- Runs on the CPU with ONNX, for amd64 and arm64. No GPU needed.
- No models in the image: download the ones for your machine from Wanmory's **Settings → How AI runs**.
- Only 1440 px previews are sent to it, never the originals or the database.

## Images

| Image | What it is |
| --- | --- |
| `yuzbit/wanmory-server` | The web app and API |
| `yuzbit/wanmory-ml` | The AI service (this image) |
| `pgvector/pgvector:pg17` | The database |

Tags: `latest` and each version, such as `0.7.3`. The same images are on `ghcr.io/yuzbit`.

## Use it with Wanmory

This image is meant to run next to `wanmory-server`. The [wanmory-server page](https://hub.docker.com/r/yuzbit/wanmory-server) has the whole Compose file. The AI part is:

```yaml
services:
  server:
    image: yuzbit/wanmory-server:latest
    environment:
      WANMORY_ML_URL: http://ml:3003
      # ...the rest is on the wanmory-server page

  ml:
    image: yuzbit/wanmory-ml:latest
    volumes:
      - ./models:/models
    environment:
      WANMORY_MODEL_DIR: /models
      WANMORY_AUTO_DOWNLOAD: "0" # models are downloaded from Settings
    restart: unless-stopped
```

Or install everything at once:

```bash
curl -fsSL https://wanmory.com/install.sh | bash
```

## Run it on another machine

To make AI faster, run the service on a stronger computer on your network and point Wanmory at it:

```bash
TOKEN=$(openssl rand -hex 24) && echo "Token: $TOKEN"
docker run -d --name wanmory-ml --restart unless-stopped \
  -p 3003:3003 -v ./models:/models \
  -e WANMORY_ML_TOKEN=$TOKEN \
  yuzbit/wanmory-ml:latest
```

In Wanmory, open **Settings → How AI runs**, choose **Remote service**, enter `http://<that-machine>:3003` and the token, test the connection and save. Keep port 3003 on your LAN or VPN, not on the internet.

On an Apple silicon Mac or with an NVIDIA GPU, running the service directly (without Docker) is much faster: see [the README](https://github.com/yuzbit/wanmory#run-the-ai-service-on-another-machine).

## Settings

| Variable | Default | What it is |
| --- | --- | --- |
| `WANMORY_MODEL_DIR` | `/models` | Where models are kept (1 to 4 GB). Mount it so they survive updates |
| `WANMORY_ML_TOKEN` | none | Access token. Set it whenever the port is reachable from other machines |
| `WANMORY_ML_PORT` | `3003` | Port |
| `WANMORY_AUTO_DOWNLOAD` | `0` | `0`: models are downloaded only when asked from Settings; `1`: when first needed |
| `WANMORY_UNLOAD_AFTER` | 5 or 30 minutes | Seconds a model may sit idle before it is unloaded to free memory; `0` keeps it loaded |
| `WANMORY_FACE_MODEL_PRELOAD` | off | `1`: load the models at start instead of at the first request |

| In the container | What it holds |
| --- | --- |
| `/models` | Models |
| `3003` | The AI service |

## On YesNAS

[YesNAS](https://www.yesnas.com) installs Wanmory, AI service included, as AI Photos from its App Store.

## License

[AGPL-3.0](https://github.com/yuzbit/wanmory/blob/main/LICENSE)
