# Sqlite dialogue store

The caller applies Schema, opens a database/sql connection and selects a namespace.
This module does not open or close a connection, register a driver, or manage migrations.

Each creation, revision replacement or deletion is a conditional SQL statement.
The entire revision is compared; binary fields preserve all session IDs and unsigned
versions. Expiration stores seconds and nanoseconds without database timestamp rounding.
Expired records are absent until the next creation or application-driven purge.

Use a caller-owned transaction to coordinate dialogue state and other local database
changes when needed. A successful write in a transaction is tentative until commit.
Database or commit failures are not CAS conflicts; they propagate. The application
chooses retry policy, transaction isolation, connectivity and housekeeping.

SQLite applications sharing one file across connections should select a busy timeout
appropriate for their workload. The driver owns busy handling; this adapter does not
retry errors. The application chooses file permissions, journal mode and durability.

## Composition

```go
// Execute the exported schema in an application migration before using the store.
store, err := sqlstore.New(db, "dialogues")
if err != nil { return err }
engine, err := dialogue.New[Step, Draft](store, 10*time.Minute)
```

Here sqlstore denotes this module, db is a caller-owned database/sql connection,
and Step and Draft are application-defined types.
