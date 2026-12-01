# Prices are live lookups, not ingested documents

Item prices change continuously, so a price stored during ingestion is wrong within hours. Sherpa fetches prices from the warframe.market API at answer time, names the source, and does not add prices to the Knowledge Base. The corpus stores stable facts such as acquisition, mechanics, and builds. The consequence is that price answers depend on an external service and need their own rate limiting, platform selection, and a short cache. The market API allows 3 requests per second and defaults to PC with crossplay on.
