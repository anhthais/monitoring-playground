# Dev JWT keys

Generated on first `make up` (regenerate with `make keys`); git-ignored. **Local development only** — never reuse these keys anywhere else.
user-svc signs access tokens with `jwt_private.pem`; api-gateway verifies them with `jwt_public.pem`.
