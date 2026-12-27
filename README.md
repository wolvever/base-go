# base-go

Go clients can use one module for HTTP requests, file transfers, authentication,
and resumable workflows. The SDK uses only the Go standard library.

## Install

Use Go 1.27 or later. Run this command in your application module.

```sh
go get github.com/wolvever/base-go@v0.1.0
```

## Create a client

The signer sends credentials only to the configured HTTPS origin.
Use a credential provider that refreshes short-lived tokens when needed.

```go
package example

import (
    "github.com/wolvever/base-go/auth"
    "github.com/wolvever/base-go/sdk"
)

func NewClient(endpoint string, credentials auth.CredentialProvider) (*sdk.Client, error) {
    return sdk.NewClient(sdk.Config{
        Endpoint: endpoint,
        Signer:   auth.Signer(endpoint, credentials),
    })
}
```

| Package | Use |
| --- | --- |
| [sdk](sdk) | Send HTTP requests, paginate results, retry operations, and transfer files. |
| [sdk/workflow](sdk/workflow) | Record progress and resume interrupted operations. |
| [sdk/wsclient](sdk/wsclient) | Open WebSockets or sign HTTP upgrades for a WebSocket library. |
| [auth](auth) | Supply, cache, and refresh credentials. |
| [auth/oauth](auth/oauth) | Authorize device and browser clients with OAuth. |
| [sdk/bce](sdk/bce) | Sign requests with BCE V2 credentials. |
| [auth/bceiam](auth/bceiam) | Verify bearer tokens with BCE IAM. |

## Migrating from the development snapshot

Change `/auth-go` to `/auth` and `/base-sdk-go` to `/sdk` in imports,
including their subpackages. Existing `/sdk` imports work unchanged.
The root server package, Gin middleware, storage adapters, and service
lifecycle packages are no longer included.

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

For incoming requests, use [bceiam.Verifier](auth/bceiam) with a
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
