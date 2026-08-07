// Tiny static file server used by the Playwright tests.
//
// Why an HTTP server (not file://): WebAssembly.instantiateStreaming and even
// fetch() of .wasm behave far more reliably over http than over file://, and the
// extension itself fetches f5.wasm over chrome-extension:// (an http-like
// origin). Serving over http mirrors that and gives us correct MIME types and
// CORS-free same-origin fetches for the fixture JPEGs.
//
// Document root is the EXTENSION directory (one level up from test/). That means:
//   /f5.wasm, /wasm_exec.js, /settings.js, /imagefinder.js  -> shipped ext files
//   /test/fixtures/...                                       -> test pages + jpgs
// So a page served at /test/fixtures/wasm-host.html can load "../../f5.wasm" etc.
//
// Exported as startServer() so playwright.config.js can boot one instance for the
// whole run and tear it down after.

const http = require("http");
const fs = require("fs");
const path = require("path");

const EXT_ROOT = path.resolve(__dirname, ".."); // the extension/ directory

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".wasm": "application/wasm",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".png": "image/png",
  ".webp": "image/webp",
  ".gif": "image/gif",
  ".svg": "image/svg+xml",
  ".txt": "text/plain; charset=utf-8",
};

function contentType(p) {
  return MIME[path.extname(p).toLowerCase()] || "application/octet-stream";
}

function createServer() {
  return http.createServer((req, res) => {
    try {
      const url = new URL(req.url, "http://localhost");
      let pathname = decodeURIComponent(url.pathname);
      if (pathname.endsWith("/")) pathname += "index.html";

      // Resolve against EXT_ROOT and refuse path traversal outside it.
      const filePath = path.normalize(path.join(EXT_ROOT, pathname));
      if (!filePath.startsWith(EXT_ROOT)) {
        res.writeHead(403);
        res.end("forbidden");
        return;
      }

      fs.readFile(filePath, (err, data) => {
        if (err) {
          res.writeHead(404, { "content-type": "text/plain" });
          res.end("not found: " + pathname);
          return;
        }
        res.writeHead(200, {
          "content-type": contentType(filePath),
          // Allow cross-origin fetch from the persistent-context extension test
          // and keep wasm streaming happy.
          "access-control-allow-origin": "*",
          "cache-control": "no-store",
        });
        res.end(data);
      });
    } catch (e) {
      res.writeHead(500, { "content-type": "text/plain" });
      res.end("server error: " + (e && e.message));
    }
  });
}

// Start on the given port (0 = random free port). Returns a promise of
// { server, port, baseURL }.
function startServer(port = 0) {
  return new Promise((resolve, reject) => {
    const server = createServer();
    server.on("error", reject);
    server.listen(port, "127.0.0.1", () => {
      const actual = server.address().port;
      resolve({
        server,
        port: actual,
        baseURL: `http://127.0.0.1:${actual}`,
      });
    });
  });
}

module.exports = { createServer, startServer, EXT_ROOT };

// Allow running standalone for manual debugging: `node server.js 8080`.
if (require.main === module) {
  const port = parseInt(process.argv[2] || "8080", 10);
  startServer(port).then(({ baseURL }) => {
    // eslint-disable-next-line no-console
    console.log("f5 test server listening at " + baseURL + " (root: " + EXT_ROOT + ")");
  });
}
