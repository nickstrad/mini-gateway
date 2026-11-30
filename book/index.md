# mini-gateway: the book

`mini-gateway` is a Go proxy that sits in front of one ordinary Postgres server. It speaks the Postgres wire protocol—the message format clients already use—so applications connect to it as if it were Postgres.

Its job is to bound both the connections and the work reaching that database. Instead of passing every client connection straight to Postgres, the proxy holds a bounded pool of database connections and lends one for a single transaction (transaction pooling). Once Postgres reports that the transaction has ended, the connection returns to the pool. It also terminates client TLS (encrypted connections) and lets identical in-flight read-only statements share one database round trip. Under overload, it enforces per-tenant admission control: each tenant, identified by its startup user name, gets a bounded queue. The proxy decides which requests wait, which run, and which are refused quickly with an error stating whether a retry is safe.

The book is complete: a preface and sixteen chapters (Chapters 1 through 15, plus Chapter 6a for the operator tools). Each chapter states the problem, explains the design and the alternatives turned down, shows real code alongside recorded output, describes how the mechanism is tested, and states where its limits sit.

The simulator comes first. Before any proxy code exists, the first two chapters build a deterministic simulator: a single-threaded test harness with a virtual clock, seeded random streams, simulated byte-stream connections, a fake Postgres, and simulated clients. Every later part of the proxy is proved in that repeatable world before it is tested against a real Postgres server.

If you are new to the project, start with the [preface](chapters/00-preface.md) for what `mini-gateway` does and refuses to do, how the chapters fit together, and what to install to run the commands locally. To jump straight to a subsystem or a generated reference table under `docs/`, use the [topic map](chapters/00-preface.md#topic-map). Every chapter is listed in order below.
