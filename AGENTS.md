# Using Mockman

Mockman serves saved HTTP responses through configurable endpoints and scenarios.
The dashboard is the usual entry point for importing generated mocks. See the
[README](README.md) for local startup, release deployment, and request routing.

## Generate an import file

- For a new set of endpoints, generate `<name>.mockman-feature.json` with
  `format: "mockman-feature"`, numeric `version: 1`, and a `feature` object.
  In the target project, open **Create feature** and upload the file.
- For one scenario on an existing endpoint, use a `.json` file with
  `format: "mockman-scenario"`, numeric `version: 1`, a top-level `scenario`
  object, and a top-level `responses` array containing its referenced responses.
  Import it into the selected endpoint. Use the same scenario and response
  fields shown below.
- For direct admin API calls, use the request schema for the chosen operation
  in [OpenAPI](backend/api/openapi.yaml). `PUT /api/config` expects a workspace
  configuration.

Use the supplied API contract, examples, or captured requests to determine
methods, paths, response statuses, headers, and payloads. State any assumptions
about missing API behavior alongside the deliverable. Save strict JSON without
comments or trailing commas. If replying with JSON for automated consumption,
return the raw JSON.

### Complete feature example

```json
{
  "format": "mockman-feature",
  "version": 1,
  "feature": {
    "id": "inventory",
    "name": "Inventory",
    "endpoints": [
      {
        "id": "get-item",
        "name": "Get item",
        "method": "GET",
        "path": "/api/items/:id",
        "enabled": true,
        "responses": [
          {
            "id": "item-found",
            "name": "Item found",
            "status": 200,
            "headers": { "Content-Type": "application/json" },
            "body": { "id": "item-001", "name": "Sample item" },
            "delayMs": 0
          }
        ],
        "scenarios": [
          {
            "id": "get-item-success",
            "name": "Return item",
            "revision": "",
            "behavior": "always",
            "count": 0,
            "responseIds": ["item-found"],
            "exhaustion": "repeat",
            "priority": 0,
            "conditions": []
          }
        ],
        "active": { "development": "get-item-success" }
      }
    ]
  }
}
```

### Rules to apply when generating mocks

- Use IDs matching `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$` and nonblank names
  up to 160 bytes. Use unique endpoint IDs within the feature and unique
  response IDs and scenario IDs within their respective arrays on each endpoint.
- Use uppercase `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, or
  `OPTIONS`. Use absolute paths starting with `/`, up to 2048 bytes,
  including any API base path. Keep hosts, query strings, and fragments out
  of `path`. A `:param` matches one path segment. Each method/path pair
  must be unique within a feature.
- Supply arrays for `endpoints`, `responses`, `scenarios`, `responseIds`,
  and `conditions`, and objects for `headers` and `active`. Use `[]` or
  `{}` where appropriate. Each endpoint can have up to 100 responses and
  100 scenarios.
- Use integer statuses from 200 to 599 and integer delays from 0 to 30000 ms.
  Use string values for headers and let Mockman set transport-managed headers
  such as `Content-Length`. Set `body` to the actual JSON value the API returns.
  For HTML, use a string with `Content-Type: text/html; charset=utf-8`.
- Use `always` with one response ID for a fixed reply. For `failFirst` and
  `failAfter`, supply IDs in `[failure, success]` order and set `count`
  to the number of initial attempts. For `sequence`, supply 1–100 IDs in
  order and choose `exhaustion: "repeat"` to hold the final response or
  `"loop"` to restart. See the [feature format reference](docs/creating-mock-response-feature-files.md)
  for JavaScript and flow scenarios.
- Use conditions such as `{"source":"query","key":"page","value":"2"}`.
  Sources are `query`, `header`, and `body`. Body keys can be dotted paths.
  Values are strings compared exactly, and all conditions must match.
  Give overlapping conditional scenarios different priorities. Higher values
  win.
- Every response, scenario, and flow reference must resolve within its
  endpoint. Map actual target environment IDs to fallback scenario IDs in
  `active`. If the target environment is unknown, use `"active": {}`
  and select a scenario after import. Import regenerates IDs and drops
  active entries for environments absent from the target project.

## Verify generated JSON

1. Check syntax with `python3 -m json.tool inventory.mockman-feature.json > /dev/null`.
2. Check references, supported values, and target environment names against the
   rules above. The dashboard importer and server validator enforce additional
   constraints, including configured file and response size limits.
3. When a Mockman instance is available for testing, import into the target
   project and use the endpoint's **Try request** action. Check the status, headers,
   body, and any requested conditional or multi-attempt behavior. Use the
   dashboard's generated URL and imported IDs for external requests. Report
   which checks ran if a live import was unavailable.

## References

- [Feature file format and advanced examples](docs/creating-mock-response-feature-files.md)
- [Complete SSO feature bundle](docs/examples/common-sso-auth.mockman-feature.json)
- [Dashboard import and ID remapping](frontend/src/workspaceTransfers.ts)
- [Backend validation](backend/internal/engine/validate.go)
