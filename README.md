# Cloud Notes API

A Go HTTP API with PostgreSQL storage, API key authentication, and a Render deployment Blueprint.

## Run locally

Open PowerShell in this folder with Docker Desktop running.

```powershell
$env:API_KEY = [Guid]::NewGuid().ToString('N')
docker compose up --build -d

$base = 'http://127.0.0.1:8090'
$headers = @{ Authorization = "Bearer $env:API_KEY" }
Invoke-RestMethod "$base/healthz"

$note = Invoke-RestMethod "$base/notes" -Method Post -Headers $headers -ContentType 'application/json' -Body (@{
    title = 'Learn Go on Render'
    body = 'Deploy the API and check its health endpoint.'
} | ConvertTo-Json)

Invoke-RestMethod "$base/notes/$($note.id)" -Headers $headers
```

Run `docker compose down` to stop the service and database. Compose keeps notes in a named volume across restarts.

## API

| Method | Path | Result |
|---|---|---|
| GET | `/healthz` | PostgreSQL readiness |
| GET | `/notes` | List up to 100 notes, newest first |
| POST | `/notes` | Create a note and return its ID |
| GET | `/notes/{id}` | Read one note |
| PUT | `/notes/{id}` | Replace a note's title and body |
| DELETE | `/notes/{id}` | Delete one note |

All note routes require `Authorization: Bearer <API_KEY>`. Send `title` and `body` as JSON for create and update. The title is required and the body can be empty. If a list response includes `next_before`, pass it as `GET /notes?before=<next_before>` to fetch the next page.

## Deploy on Render

1. Open [Render Blueprints](https://dashboard.render.com/blueprints) and create a Blueprint.
2. Choose the GitHub repository containing this project and review the two free resources in `render.yaml`.
3. Deploy, then open `https://<your-service>.onrender.com/healthz` to check readiness.
4. Read the generated `API_KEY` in the service's Environment tab and use it in the same Authorization header as above.

The Blueprint puts the web service and PostgreSQL database in Singapore. Render provides the database URL through its private network, and the app creates its table on startup. Free Render Postgres databases expire 30 days after creation. [Render free plan limits](https://render.com/docs/free)

## Test

```powershell
go test ./...
go vet ./...
```
