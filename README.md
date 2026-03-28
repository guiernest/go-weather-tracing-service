# Sistema distribuído de clima (Go + OpenTelemetry + Zipkin)

Dois microsserviços em Go: o **Service A** recebe um CEP, valida e encaminha para o **Service B**, que consulta o ViaCEP e a WeatherAPI, converte temperaturas e devolve a resposta. A observabilidade usa **OpenTelemetry** (export OTLP para o **Collector**) e traços visualizados no **Zipkin**.

## Arquitetura

- **Service A** (`:8080`): `POST /` com JSON `{ "cep": "29902555" }`.
- **Service B** (`:8081`): `POST /weather` — orquestra ViaCEP + WeatherAPI.
- **OTEL Collector**: recebe OTLP (`4317` gRPC, `4318` HTTP) e envia traços ao Zipkin.
- **Zipkin** (`:9411`): UI para rastrear o fluxo `cliente → Service A → Service B → APIs externas`.

Spans manuais no Service B:

- `cep_lookup` — chamada ao ViaCEP.
- `temperature_lookup` — chamada à WeatherAPI.

## Pré-requisitos

- Docker e Docker Compose
- Chave gratuita em [WeatherAPI](https://www.weatherapi.com/) (cadastro e cópia da API key)

## Configuração local

1. Copie o arquivo de ambiente e preencha a chave:

   ```bash
   cp .env.example .env
   ```

   Edite `.env` e defina `WEATHER_API_KEY` com sua chave da WeatherAPI.

2. Suba todo o ecossistema:

   ```bash
   docker compose up --build
   ```

   Se o seu ambiente usar o plugin legado, use `docker-compose up --build`.

   Na primeira execução as imagens são construídas; os serviços passam a enviar traços ao Collector e este encaminha ao Zipkin.

## Chamando o Service A

Com o compose em execução, o Service A fica em `http://localhost:8080`.

Exemplo com `curl`:

```bash
curl -s -X POST http://localhost:8080/ \
  -H "Content-Type: application/json" \
  -d '{"cep":"01001000"}'
```

Resposta de sucesso (exemplo de formato):

```json
{
  "city": "São Paulo",
  "temp_C": 28.5,
  "temp_F": 83.3,
  "temp_K": 301.5
}
```

### Validação do CEP (Service A)

- O campo `cep` deve ser **string** com **exatamente 8 dígitos** numéricos.
- Caso inválido: HTTP **422** e corpo `{"message":"invalid zipcode"}`.

### Códigos no Service B

- **200**: cidade e temperaturas em °C, °F e K.
- **422**: `{"message":"invalid zipcode"}`.
- **404**: `{"message":"can not find zipcode"}` (CEP inexistente no ViaCEP).

## Zipkin (traços distribuídos)

Com o compose ativo, abra no navegador:

**http://localhost:9411**

Em **Run Query** → **Service Name**, escolha `service-a` ou `service-b` e clique em **Run Query** para ver os traços. Você deve ver a cadeia que inclui a requisição HTTP ao Service A, a chamada ao Service B e os spans `cep_lookup` e `temperature_lookup`.

## Execução sem Docker (opcional)

Na raiz do repositório, com Go 1.22+:

```bash
export WEATHER_API_KEY="sua-chave"
export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:4318"
```

Terminal 1 — Service B:

```bash
go run ./cmd/service-b
```

Terminal 2 — Service A:

```bash
export SERVICE_B_URL="http://127.0.0.1:8081/weather"
go run ./cmd/service-a
```

O Collector e o Zipkin podem continuar via `docker compose up zipkin otel-collector` se desejar apenas a infraestrutura de traços.

## Estrutura do repositório

```
cmd/service-a/    # Entrada HTTP
cmd/service-b/    # Orquestração ViaCEP + clima
internal/servicea/
internal/serviceb/
internal/telemetry/
```

## Fórmulas de temperatura

- Fahrenheit: \(F = C \times 1{,}8 + 32\)
- Kelvin: \(K = C + 273\) (conforme especificação do projeto)

## Licença

Uso educacional / demonstração.
