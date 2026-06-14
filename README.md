Банковское API  
REST API банковской системы, разработанной на Go. Включает регистрацию пользователей, JWT-аутентификацию, управление счетами, переводы, работу с картами (с проверкой по алгоритму, шифрованием PGP и контролем через HMAC), кредитами с аннуитетным графиком, аналитику, прогнозирование баланса, поддержку SMTP и интеграцию с SOAP API Центрального Банка РФ.

**Технологический стек**  
- Go 1.25.0  
- PostgreSQL 17 с расширением pgcrypto  
- gorilla/mux для маршрутизации  
- lib/pq — драйвер для PostgreSQL  
- golang-jwt/jwt/v5 для работы с JWT  
- logrus для логирования  
- bcrypt, HMAC-SHA256 и PGP для защиты данных  
- go-mail/mail/v2 для отправки почты  
- beevik/etree для работы с XML и SOAP

**Основные эндпоинты**  
Публичные:  
- POST /register (регистрация)  
- POST /login (вход)  

Защищённые (требуется заголовок Authorization: Bearer <token>):  
- POST /accounts (создание счёта)  
- GET /accounts (список счетов)  
- POST /accounts/deposit (пополнение счёта)  
- POST /transfer (перевод)  
- POST /cards (выпуск карты)  
- GET /cards (список карт)  
- POST /cards/pay (оплата картой)  
- POST /credits (оформление кредита)  
- GET /credits/{creditId}/schedule (график кредита)  
- GET /analytics (аналитика)  
- GET /accounts/{accountId}/predict?days=30 (прогноз баланса)

Пример быстрого использования:  
```bash
curl -X POST http://localhost:8080/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"dev@example.com","username":"dev_user","password":"strongpass"}'

TOKEN=$(curl -s -X POST http://localhost:8080/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"dev@example.com","password":"strongpass"}' | jq -r .token)

curl -X POST http://localhost:8080/accounts \
  -H "Authorization: Bearer $TOKEN"
```

Финансовые суммы передаются в копейках (например, 10000 = 100.00 RUB) для исключения ошибок, связанных с плавающей точкой.

Переменные окружения (основные):  
- HTTP_ADDR — адрес сервера (пример: :8080)  
- DATABASE_URL — строка подключения к PostgreSQL  
- JWT_SECRET — секрет подписи JWT  
- PGP_PASSPHRASE — пароль для PGP-шифрования карт  
- HMAC_SECRET — ключ HMAC для карт  
- LOG_LEVEL — уровень логирования  
- BANK_RATE_MARGIN — маржа банка к ставке ЦБ РФ  
- SMTP_HOST, SMTP_PORT, SMTP_USER, SMTP_PASS, SMTP_FROM — настройки SMTP для отправки писем  

Примеры запросов:  
- Пополнение счета:  
```bash
curl -X POST http://localhost:8080/accounts/deposit \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"account_id":1,"amount_kopecks":500000}'
```

- Выпуск карты:  
```bash
curl -X POST http://localhost:8080/cards \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"account_id":1}'
```

- Оплата картой:  
```bash
curl -X POST http://localhost:8080/cards/pay \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"card_id":1,"amount_kopecks":129900,"merchant":"Online shop"}'
```

- Оформление кредита:  
```bash
curl -X POST http://localhost:8080/credits \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"account_id":1,"principal_kopecks":10000000,"term_months":12}'
```

- Получение аналитики за текущий месяц:  
```bash
curl http://localhost:8080/analytics \
  -H "Authorization: Bearer $TOKEN"
```

- Прогноз баланса на 30 дней:  
```bash
curl 'http://localhost:8080/accounts/1/predict?days=30' \
  -H "Authorization: Bearer $TOKEN"
```

Сценарий перевода между двумя пользователями:  
1. Регистрация второго пользователя:  
```bash
curl -X POST http://localhost:8080/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"friend@example.com","username":"friend_user","password":"strongpass"}'

FRIEND_TOKEN=$(curl -s -X
POST http://localhost:8080/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"friend@example.com","password":"strongpass"}' | jq -r .token)

curl -X POST http://localhost:8080/accounts \
  -H "Authorization: Bearer $FRIEND_TOKEN"
```

2. Получение id счёта второго пользователя и выполнение перевода:  
```bash
curl -X POST http://localhost:8080/transfer \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"from_account_id":1,"to_account_id":2,"amount_kopecks":25000}'
```

**Безопасность**  
Все пароли и CVV хранятся в виде bcrypt-хешей.
Сокращённый вариант продолжения текста:

Для номера карты и связанных полей вычисляется HMAC-SHA256. JWT действует 24 часа. Доступ к счетам, картам и кредитам проверяется по user_id. Входные DTO валидируются в обработчиках, бизнес-правила — в сервисах и репозиториях, что предотвращает некорректные запросы.

Для платежей, переводов, кредитов и штрафов отправляются SMTP-уведомления. Если SMTP не настроен, сервис пишет debug и не прерывает работу.

Аналитика (GET /analytics) возвращает доходы, расходы, чистый итог (net_kopecks), кредитную нагрузку и разбивку операций по типам.

Тестирование: go test ./.... Сборка: go build ./cmd/api.

**Запуск**  
- Выполнить `docker compose up -d`  
- Создать файл окружения на основе примера: `cp .env.example .env`  
- Загрузить переменные окружения `set -a && source .env && set +a`  
- Запустить сервер командой `go run ./cmd/api`  
- Проверить доступность сервера: `curl http://localhost:8080/health`
 Интеграция с ЦБ РФ осуществляется через https://www.cbr.ru/DailyInfoWebServ/DailyInfo.asmx; 
