# checks

Two test pages that need only Node.js:

    node server.mjs        # http://localhost:4300, or PORT=...

- `/` uses what real apps use: a form, storage, cookies, a socket, a pop-up, a download. It lists what works.
- `/hostile` tries to get at weft from inside the canvas. Every line must say `refused`.
