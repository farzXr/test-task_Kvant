# Users Service

HTTP-сервис получает пользователей из `jsonplaceholder.typicode.com`, преобразует ответ во внутреннюю модель и кэширует результаты на 1 минуту.

## Запуск

```bash
docker compose up --build
```

Сервис будет доступен на `http://localhost:8080`.

## API

```bash
curl http://localhost:8080/users
curl http://localhost:8080/users/1
```

Ответ сервиса использует собственную модель:

```json
{
  "id": 1,
  "full_name": "Leanne Graham",
  "email": "Sincere@april.biz",
  "company": "Romaguera-Crona",
  "city": "Gwenborough"
}
```

## Конфигурация

- `PORT`, по умолчанию `8080`
- `UPSTREAM_BASE_URL`, по умолчанию `https://jsonplaceholder.typicode.com`
- `UPSTREAM_TIMEOUT`, по умолчанию `5s`
- `CACHE_TTL`, по умолчанию `1m`
- `MAX_UPSTREAM_CONCURRENCY`, по умолчанию `8`

## Тесты

```bash
go test ./...
```
