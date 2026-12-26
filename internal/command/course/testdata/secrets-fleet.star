host("web-01", vars = {
    "db_password": "plain-password-123",
    "ref_password": secret("env:PW"),
    "nested": {"api_token": "tok-secret-456", "ok": "visible"},
})
