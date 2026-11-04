package controller

const frameHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="thomas-widget" content="{{.Meta}}">
<title>ThomasAgent chat</title>
<link rel="stylesheet" href="/widget/assets/{{.CSS}}">
<script type="module" src="/widget/assets/{{.JS}}"></script>
</head>
<body><main id="app"><p>{{.Greeting}}</p></main></body>
</html>
`
