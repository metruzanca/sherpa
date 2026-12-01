export default {
  async fetch(request) {
    const url = new URL(request.url);
    const target = url.searchParams.get("url");
    if (!target || !target.startsWith("https://api.warframe.market/")) {
      return new Response("invalid target", { status: 400 });
    }
    const headers = {
      Accept: "application/json",
      "User-Agent": "SherpaBot/0.1",
      Platform: request.headers.get("Platform") || "pc",
      Crossplay: "true",
    };
    const response = await fetch(target, { headers });
    return new Response(response.body, {
      status: response.status,
      headers: { "Content-Type": "application/json" },
    });
  },
};
