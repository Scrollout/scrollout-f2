import "@typespec/http";

using TypeSpec.Http;

/** Types that the HTTP contracts share. */
namespace ScrolloutF2;

/** Number of a revision: microseconds of the database clock. */
@minValue(1)
@example(1766757600000000)
@friendlyName("RevisionNumber")
scalar RevisionNumber extends int64;

/** 1 is strict, 10 is permissive. */
@friendlyName("SpamLevel")
union SpamLevel {
  1,
  5,
  10,
}

/** Absolute or relative address (RFC 3986). */
@friendlyName("UriReference")
@format("uri-reference")
scalar UriReference extends string;

/** RFC 9457. No internal details. `instance` finds the log entry. */
@friendlyName("Problem")
model Problem {
  /**
   * Address of the description. It ends with one of: `unauthenticated`, `role-missing`, `not-found`, `malformed`, `invalid-values`,
   * `precondition-required`, `domain-changed`, `domain-exists`, `domains-not-in-revision`, `too-large`,
   * `unsupported-media-type`, `method-not-allowed`, `unavailable`, `internal`.
   */
  @pattern("^https://github\\.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems\\.md#[a-z]+(-[a-z]+)*$")
  type: url;

  title: string;
  status: int32;
  detail?: string;

  /** E.g. `urn:trace:4bf92f3577b34da6a3ce929d0e0e4736`. */
  instance: UriReference;
}

/** Body of each error answer. */
model ProblemBody<T extends Problem = Problem> {
  @header contentType: "application/problem+json";
  @body problem: T;
}

/** This resource does not exist. */
model NotFound {
  @statusCode _: 404;
  ...ProblemBody;
}

/** Any other error, e.g. `503` while the store is away. */
@error
model OtherError {
  ...ProblemBody;
}
