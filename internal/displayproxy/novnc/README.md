The embedded RFB client is [noVNC 1.7.0](https://github.com/novnc/noVNC/tree/v1.7.0).
The JavaScript bundle is generated from the unmodified npm release. Its
license notices and the upstream authors list are included here.

Run these commands in a scratch directory to regenerate the bundle:

```sh
npm install --ignore-scripts --save-exact @novnc/novnc@1.7.0
npx --yes esbuild@0.27.0 node_modules/@novnc/novnc/core/rfb.js --bundle --minify --format=esm --target=esnext --legal-comments=eof --outfile=novnc.js
```
