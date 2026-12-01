# SQLite with sqlite-vec for the knowledge base

Sherpa needs a searchable corpus of game documents. Postgres with pgvector would make concurrent ingestion and horizontal scaling easier, but the deployment target is a single Railway service, and we prefer one process and one volume. We use SQLite in WAL mode with sqlite-vec on a persistent volume. The consequence is that ingestion and chat share one process and one database file, so there is no separate ingestion service with direct database access. Revisit Postgres if write contention or corpus size outgrows SQLite.
