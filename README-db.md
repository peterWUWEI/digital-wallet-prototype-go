## Local MySQL (Docker)

### Start

```bash
docker compose -f docker-compose.mysql.yml up --build
```

MySQL will be available on `localhost:3306`.

### Start (MySQL + Redis)

```bash
docker compose -f docker-compose.local.yml up --build
```

### Credentials

- **database**: `digital_wallet`
- **root user**: `root` / `root`
- **app user**: `app` / `app`

### Stop

```bash
docker compose -f docker-compose.mysql.yml down
```

```bash
docker compose -f docker-compose.local.yml down
```

### Reset data (drops all data)

```bash
docker compose -f docker-compose.mysql.yml down -v
```

```bash
docker compose -f docker-compose.local.yml down -v
```

