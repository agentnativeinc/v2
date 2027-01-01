const fs = require("fs"), path = require("path");
const [, , root, pfx, passphrase] = process.argv;
require("https").createServer({ pfx: fs.readFileSync(pfx), passphrase }, (req, res) => {
  const f = path.join(root, new URL(req.url, "https://v2.video").pathname);
  const ok = fs.existsSync(f) && fs.statSync(f).isFile();
  console.log(ok ? 200 : 404, req.url, req.headers["user-agent"]);
  res.writeHead(ok ? 200 : 404, { "content-type": /\.(ps1|sh|txt)$/.test(f) ? "text/plain; charset=utf-8" : "application/octet-stream" });
  ok ? fs.createReadStream(f).pipe(res) : res.end("not found");
}).listen(443, "127.0.0.1");
