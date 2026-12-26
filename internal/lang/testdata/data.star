def main(ctx):
    doc = yaml.decode("a: 1\nb: [x, 2.5, true, null]\nc: {d: '08'}\n")
    return [
        doc,
        json.decode(json.encode({"k": [1, 2]})),
        template.render("{{.name}} on {{.port}}{{range .xs}} {{.}}{{end}}", name = "web", port = 80, xs = ["a", "b"]),
        struct(a = 1).a,
        yaml.decode(""),
    ]
