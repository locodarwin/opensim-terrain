// Package web embeds the browser half of the app.
package web

import "embed"

//go:embed index.html *.css *.js vendor/*.js vendor/three-LICENSE.txt
var Files embed.FS
