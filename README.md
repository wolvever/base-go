# base-go

Build Go HTTP services and clients with Gin, explicit resource lifecycles,
and optional storage adapters. The example runs on loopback with no
external services or credentials.

## Run the example

Use Go 1.26.10 or later. From the repository root, run

```sh
go run ./examples/service
```

In another terminal, run

```sh
curl -i -H "X-Request-ID: demo-42" http://127.0.0.1:8080/ping
```

Expect HTTP 200, the body `pong`, and `X-Request-ID: demo-42`.
Omit the header to generate a UUID. Unknown routes return HTTP 404 with
the same ID in the JSON field `requestId`.

## Choose packages

| Package | Use |
| --- | --- |
| [host](host) and [middleware](middleware) | Create a Gin router, handle errors, and track requests. |
| [module](module) | Start dependencies first. Roll back failed startup and stop in reverse order. |
| [db](db), [db/mongodb](db/mongodb), [redis](redis) | Connect to SQL databases, MongoDB, or Redis. SQLite uses a pure Go driver. |
| [auth-go](auth-go) and [oauth](auth-go/oauth) | Supply bearer tokens, refresh credentials, and authorize browser or device clients. |
| [sdk](sdk) | Paginate results, send HTTP requests, retry operations, and transfer files. |
| [workflow](sdk/workflow) and [wsclient](sdk/wsclient) | Record workflow progress and dial WebSocket endpoints. |
| [idempotence](idempotence) | Deduplicate requests in one process. |
| [pkg](pkg) and [binder](pkg/binder) | Read JSON, TOML, or YAML files and bind HTTP input. |

The root package is named `server`. All packages share one Go module.
The router has no default authentication. Install your authentication
middleware before protected routes. For JSON POST requests that use
`clientToken`, place `IdempotenceWithStore` after authentication and
supply a stable caller scope. An empty scope bypasses the store.

## SDK imports

Import `github.com/wolvever/base-go/sdk` for both pagination and HTTP requests.

If you used `base-sdk-go`, replace that path segment with `sdk` in each
import, including `bce`, `workflow`, and `wsclient`. Change `basesdk.` to
`sdk.` or keep the old name with an import alias. Existing pagination
imports work without changes.

## Optional BCE support

The default client sends unsigned requests and reads `X-Request-ID`.
Only clients you configure use BCE. Both adapters use public Go packages
and require no cloud SDK or build tags.

For outgoing requests, import [bce](sdk/bce) and pass a BCE V2
signer to [sdk](sdk). Use a trusted HTTPS service endpoint.

```go
func newClient(endpoint string, credentials bce.CredentialProvider) (*sdk.Client, error) {
    signer, err := bce.NewSigner(bce.Config{
        Region: "bj", Service: "bos", CredentialProvider: credentials,
    })
    if err != nil {
        return nil, err
    }
    return sdk.NewClient(sdk.Config{
        Endpoint: endpoint, Signer: signer, RequestIDHeader: "X-Bce-Request-Id",
    })
}
```

Set the region and service to match the endpoint. For temporary credentials,
return the session token and expiry time from the provider. The signer
caches credentials and shares refreshes across concurrent requests.

For incoming requests, use [bceiam.Verifier](auth-go/bceiam) with a
versioned HTTPS IAM endpoint and a console credential provider.
Call `Authenticate` to verify a bearer token. Apply your own access
policy to the returned identity before serving the request.

## Check the code

```sh
go test ./...
go vet ./...
```

## License

base-go is licensed under the [Apache License, Version 2.0](LICENSE).
