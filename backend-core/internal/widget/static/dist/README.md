# Generated widget assets

Run `task widget:build` at the repository root before a local Go build. The widget
build writes loader.js, hashed frame JS/CSS and manifest.json here. These outputs
are ignored by git. Docker builds them in its Node stage before compiling Go.
Without a complete build the widget asset routes return 503 and log once.
