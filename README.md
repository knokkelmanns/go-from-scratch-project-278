# Сокращатель ссылок (Go)

[![hexlet-check](https://github.com/knokkelmanns/go-from-scratch-project-278/actions/workflows/hexlet-check.yml/badge.svg)](https://github.com/knokkelmanns/go-from-scratch-project-278/actions)
[![CI](https://github.com/knokkelmanns/go-from-scratch-project-278/actions/workflows/ci.yml/badge.svg)](https://github.com/knokkelmanns/go-from-scratch-project-278/actions/workflows/ci.yml)

Сервис создаёт короткие ссылки, перенаправляет по ним на исходный адрес и сохраняет статистику посещений. Есть REST API и веб-интерфейс.

Приложение: https://go-from-scratch-project-278-cxro.onrender.com

Учебный проект Хекслета: https://ru.hexlet.io/programs/go-from-scratch


## Стек

- Go, Gin
- PostgreSQL, sqlc, goose
- Caddy, Docker, Render
- Sentry

## Установка

Понадобятся Go 1.26+, Node.js 22+ и PostgreSQL.

```bash
git clone https://github.com/knokkelmanns/go-from-scratch-project-278.git
cd go-from-scratch-project-278
npm install
```

Переменные окружения:

| Переменная | Назначение |
|---|---|
| `DATABASE_URL` | подключение к PostgreSQL, обязательна |
| `BASE_URL` | адрес сайта для коротких ссылок, по умолчанию `http://localhost:8080` |
| `SENTRY_DSN` | DSN проекта Sentry, необязательна |

Примените миграции и запустите API вместе с интерфейсом:

```bash
export DATABASE_URL='postgres://postgres:password@localhost:5432/appdb?sslmode=disable'
go tool goose -dir ./db/migrations postgres "$DATABASE_URL" up
npm run dev
```

Интерфейс откроется на http://localhost:5173, API — на http://localhost:8080. Только API запускает `go run .`.

## Использование

Создать короткую ссылку (без `short_name` имя сгенерируется):

```bash
curl -X POST http://localhost:8080/api/links \
  -d '{"original_url":"https://example.com/long-url","short_name":"exmpl"}'
```

```json
{"id":1,"original_url":"https://example.com/long-url","short_name":"exmpl","short_url":"http://localhost:8080/r/exmpl"}
```

Перейти по ней:

```bash
curl -i http://localhost:8080/r/exmpl
```

```
HTTP/1.1 302 Found
Location: https://example.com/long-url
```

| Метод | Путь | Действие |
|---|---|---|
| `GET` | `/api/links` | список ссылок |
| `POST` | `/api/links` | создать ссылку |
| `GET` | `/api/links/:id` | получить ссылку |
| `PUT` | `/api/links/:id` | изменить ссылку |
| `DELETE` | `/api/links/:id` | удалить ссылку |
| `GET` | `/api/link_visits` | список посещений |
| `GET` | `/r/:code` | перейти по короткой ссылке |

Списки поддерживают пагинацию: `?range=[0,9]` вернёт первые 10 записей, общее количество придёт в заголовке `Content-Range`.

## Тесты и линтер

```bash
go test -race ./...
golangci-lint run ./...
```

Тестам API нужна база из `DATABASE_URL`: они работают во временных схемах и не меняют данные. Без этой переменной они пропускаются.

---

<details>
<summary>Автоматические тесты Хекслета</summary>

Тесты запускаются на каждый коммит. За запуск отвечает файл `.github/workflows/hexlet-check.yml` — не удаляйте и не переименовывайте ни его, ни репозиторий.

</details>

## О Хекслете

[Хекслет](https://ru.hexlet.io/) — школа программирования: авторские программы обучения с практикой, поддержкой наставников и реальными проектами, которые остаются в резюме. Этот репозиторий — один из таких проектов.
