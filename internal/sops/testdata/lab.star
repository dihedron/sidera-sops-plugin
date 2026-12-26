load("@op//http", "http")
REQUIRES = requires(sidera = "[0.13.0,)")

def main(ctx):
    send = lambda ref: http.request(url = "URL", secret_body = secret(ref)).out.body
    return [send("sops:secrets.yaml#db.password"), send("sops:secrets.yaml#db.users[0].password")]
