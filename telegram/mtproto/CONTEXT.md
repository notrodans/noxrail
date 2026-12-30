# MTProto context

The module provides native gotd client construction, explicit sequential authorization
and private file session storage. The caller chooses the session, client options,
lifetime and login callbacks.

Run and Start are mutually exclusive on a client. The SDK owns reconnection and
primary connection state. Confirmed loss of authorization stops the client by
default; callers may supply their own native OnAuthLost handler.

The application owns account identity and exclusive session use. The file adapter
serializes access within one instance and atomically replaces a file in a private
directory on supported filesystems. An explicit empty write removes the stored session.
It is not a cross-process lease or an encrypted
vault. Session bytes are credentials; keep them out of logs and version control.

Flood-wait evidence belongs to a specific RPC. It is not a retry policy or proof
about an earlier uncertain result.
