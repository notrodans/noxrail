# Payments core

This module owns provider-independent financial values and correlation rules for
one-time payments. Instances of a payment account identify a provider, environment
and merchant verified by the provider adapter.

An intent freezes the expected amount and optional payer. An invoice is a distinct
provider-confirmed payment route; the external invoice ID can be absent when the
provider returns only an official link. The adapter validates provider-specific
identities, limits, links and evidence.

A receipt describes a confirmed physical payment scoped to its authenticated
account. Missing facts do not imply a contradiction; two compatible observations
can differ in source or time. A refund describes a confirmed return of funds.

Matching a receipt to an intent is a financial decision only. The application
owns order identity, eligibility, fulfillment, entitlements and reversal policy.
Multiple intents or payments can relate to one application order. No order
identifier, callback, or application dependency is required by Payments.

Persistence owns durable receipt identity, invoice dispatch authorization,
concurrent matching and observation retention. It must not turn an absent result
into evidence of failure or retry an external mutation automatically. A matching
quote alone neither proves transfer nor permits a product effect.
