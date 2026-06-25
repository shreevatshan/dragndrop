# Drag 'n Drop File Sharing Web Application

A lightweight file sharing web application built with Go that allows users to upload and download files without authentication.

- **Docker Hub:** [`shreevatshan/dragndrop`](https://hub.docker.com/r/shreevatshan/dragndrop)
- **Source code:** [github.com/shreevatshan/dragndrop](https://github.com/shreevatshan/dragndrop)

## Features

- Simple and intuitive user interface
- File upload with drag and drop functionality
- File selection via traditional file picker
- Folder upload with maintained directory structure
- List of all uploaded files with download links
- Copy download URL to clipboard
- Download folders as ZIP files
- Per-file auto-delete (TTL): the uploader chooses how long a file lives (default 30 days), or "Never"; a background sweeper removes expired files
- Responsive design that works on mobile and desktop

## Quick Start with Docker

The fastest way to run the application is with the published image.

```bash
docker run -d \
  --name dragndrop \
  -p 8080:8080 \
  -e PUBLIC_DOMAIN=files.example.com \
  -v dragndrop_uploads:/app/static/uploads \
  shreevatshan/dragndrop:latest
```

The server will start at http://localhost:8080

`PUBLIC_DOMAIN` is **required** — set it to the address other machines reach this host on (its LAN IP, hostname, or domain). It's the host that shareable **Copy link** URLs point at, so a link you copy still resolves when pasted on another machine. The container refuses to start without it.

Uploaded files are persisted in the `dragndrop_uploads` volume so they survive container recreation.

### Using Docker Compose

Create a `docker-compose.yaml`:

```yaml
services:
  dragndrop:
    image: shreevatshan/dragndrop:latest
    container_name: dragndrop
    restart: unless-stopped
    environment:
      # REQUIRED — host that shareable "Copy link" URLs point at.
      - PUBLIC_DOMAIN=${PUBLIC_DOMAIN:?set PUBLIC_DOMAIN to your host's address}
    ports:
      # Change HOST_PORT to publish on a different host port.
      - "${HOST_PORT:-8080}:8080"
    volumes:
      # Persist uploaded files across container recreation.
      - uploads:/app/static/uploads

volumes:
  uploads:
```

Then run:

```bash
PUBLIC_DOMAIN=files.example.com docker compose up -d
```

### Configuration

Each setting is read from a **command-line flag** if present, otherwise an **environment variable**, otherwise its default (flags win over env):

| Flag | Env | Default | Purpose |
|------|-----|---------|---------|
| `-public-domain` | `PUBLIC_DOMAIN` | **required** | Host (or full origin) that shareable **Copy link** URLs point at |
| `-port` | `PORT` | `8080` | Port the server binds to |
| `-basepath` | `BASE_PATH` | _(none)_ | Path prefix the app is served under, e.g. `/fileshare` |
| `-default-ttl` | `DEFAULT_TTL` | `30d` | Time-to-live applied when an upload omits one (e.g. `30d`, `12h`, or `never`) |
| `-cleanup-interval` | `CLEANUP_INTERVAL` | `1m` | How often the background sweeper deletes expired files (e.g. `1h`, `30m`) |


Only the **Copy link** action uses the public domain; assets, uploads and downloads are loaded relative to the page, so the app itself still works fine when you browse it via `localhost`.

### Auto-delete (TTL)

When uploading, the **Auto-delete after** field sets how long the file is kept before it is
automatically removed. It accepts a duration using days, hours, minutes and seconds — for
example `30d`, `12h`, `1h30m`, or `90s`. Tick **Never expire** to keep the file indefinitely.
If the field is left blank the server falls back to `DEFAULT_TTL` (30 days by default).

Expiry timestamps are persisted in a hidden `.metadata.json` file inside the uploads
directory, so they survive restarts and ride along with the uploads volume. A background
sweeper (see `CLEANUP_INTERVAL`) deletes expired files; a file may remain downloadable for up
to one sweep interval after its expiry.

Examples:

```bash
docker run -d -p 8080:8080 \
  -e PUBLIC_DOMAIN=https://files.example.com \
  -v dragndrop_uploads:/app/static/uploads \
  shreevatshan/dragndrop:latest
```

### Supported Tags

- `latest` — the most recent build
- The image is multi-arch and runs on `linux/amd64` and `linux/arm64`.

## Running from Source

If you'd rather build and run the application directly, you'll need **Go 1.16 or higher**.

```bash
# Clone the repository
git clone https://github.com/shreevatshan/dragndrop.git
cd dragndrop

# Run the application
go run main.go
```

The server will start at http://localhost:8080

`-public-domain` is required; the other flags (and their environment-variable equivalents) are optional:

```bash
# Required public domain, plus a custom port and path prefix
go run main.go -public-domain files.example.com -port 9000 -basepath /fileshare

# Equivalent via environment variables
PUBLIC_DOMAIN=files.example.com PORT=9000 BASE_PATH=/fileshare go run main.go
```

### Building the Docker image yourself

```bash
git clone https://github.com/shreevatshan/dragndrop.git
cd dragndrop
docker build -t dragndrop .
```

## Usage

1. Open your web browser and navigate to http://localhost:8080
2. Choose between "Upload Files" or "Download Files" tabs
3. To upload files:
   - Drag and drop files onto the upload area, or
   - Click "Choose Files" to select individual files from your device
   - Click "Choose Folder" to select and upload an entire folder with its structure
4. To download files:
   - Click the "Download Files" tab to see all uploaded files and folders
   - For individual files:
     - Click "Download" to download a file directly
     - Click "Copy URL" to copy the download link to your clipboard
   - For folders:
     - Click "Download" to download the entire folder as a ZIP archive

## Project Structure

```
.
├── main.go                # Go server implementation
├── Dockerfile             # Multi-arch container build
├── docker-compose.yaml    # Compose deployment
├── templates/
│   └── index.html         # HTML template for the web interface
├── static/
│   ├── css/
│   │   └── style.css      # CSS styles
│   ├── js/
│   │   └── app.js         # JavaScript functionality
│   └── uploads/           # Directory for uploaded files
└── README.md              # This file
```

## License

This project is open source and available under the [MIT License](https://github.com/shreevatshan/dragndrop/blob/master/LICENSE).
