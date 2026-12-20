import express from "express";
const app = express();
app.get("/", (req, res) => res.redirect("https://example.com/"));
app.listen(3000);
