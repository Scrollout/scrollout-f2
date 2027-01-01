import "@typespec/http";
import "@typespec/openapi";
import "./common.tsp";

using TypeSpec.Http;
using TypeSpec.OpenAPI;

/**
 * Internal calls between `smtp-access` and `config-api`. No proxy exposes them.
 *
 * - `config-read`, port 8081: `/publishedRevisions`. Only `smtp-access` may call it.
 * - `smtp-access`, port 8081: `/revisionState`. Only `config-worker` may call it.
 * - Each call takes and passes on `traceparent` and `tracestate` (W3C Trace Context).
 * - The mesh checks the caller by its workload identity (`AuthorizationPolicy`). A NetworkPolicy also limits it.
 */
@service(#{ title: "Scrollout F2 published revisions and revision state" })
@info(#{
  version: "0.1.0",
  contact: #{
    name: "Scrollout F2",
    url: "https://github.com/Scrollout/scrollout-f2-gateway",
  },
  license: #{
    name: "MIT",
    url: "https://github.com/Scrollout/scrollout-f2-gateway/blob/main/LICENSE",
  },
})
@tagMetadata(
  "revisions",
  #{ description: "Published revisions, and which of them a server uses" }
)
@useAuth(NoAuth)
namespace ScrolloutF2.PublishedRevisions;

model RevisionList {
  /** Absent before the first revision. */
  current?: RevisionNumber;

  newestApplied?: RevisionNumber;

  /** The newest applied revision and each newer published one. */
  revisions: RevisionNumber[];

  /** Revisions of this list with a row in `refusal`. `smtp-access` never loads them, leaves one that it uses, and removes them from its disk. */
  refused: RevisionNumber[];
}

model NextHopAddress {
  host: string;
  @minValue(1) @maxValue(65535) port: int32;
}

model PublishedDomain {
  domain: string;
  nextHop: NextHopAddress;
  spamLevel: SpamLevel;
}

/** One published revision. It never changes. */
model PublishedRevision {
  /**
   * `smtp-access` refuses an unknown number with `unknownFormat`. It ignores unknown fields and logs them.
   * So `config-api` raises the number if an old `smtp-access` must not ignore a new field.
   */
  formatVersion: 1;

  revision: RevisionNumber;

  /** The revision from which this one was built. Absent for the first one. If it is refused, `smtp-access` refuses this one with `baseRefused`. */
  baseRevision?: RevisionNumber;

  /** Each name occurs once. */
  domains: PublishedDomain[];
}

/** A later version can add values. `config-worker` accepts each value of 1 to 64 letters. */
enum RefusalReason {
  unknownFormat,
  invalidContent,
  cannotStoreRevision,
  baseRefused,
}

model RefusedRevision {
  revision: RevisionNumber;
  reason: RefusalReason;
}

/** The state in memory, not a promise about later messages. */
model RevisionState {
  /** Absent before the first revision. */
  current?: RevisionNumber;

  /** Refused by this server, also before its last start. The newest applied revision is never in this list. */
  refused: RefusedRevision[];

  /** The `refused` revisions of the last fetched list. Empty while one of them is `current` or on the disk. `config-worker` stores `failed` only for revisions in `removed`. */
  removed: RevisionNumber[];
}

/** The state changed. */
model ChangedList {
  @statusCode _: 200;
  @header("ETag") eTag: string;
  @body list: RevisionList;
}

/** Nothing changed. */
model Unchanged {
  @statusCode _: 304;
}

@route("/publishedRevisions")
@tag("revisions")
interface Published {
  /** Current number and list, read in one database statement. */
  @operationId("getPublishedRevisions") @get getPublishedRevisions(
    /** The `ETag` of the last list that the caller got. With an equal one, the answer is `304`. */
    @header ifNoneMatch?: string,
  ): ChangedList | Unchanged | OtherError;

  /** One published revision. */
  @operationId("getPublishedRevision") @get getPublishedRevision(
    /** Number of the revision. */
    @path revision: RevisionNumber,
  ): PublishedRevision | NotFound | OtherError;
}

@route("/revisionState")
@tag("revisions")
interface State {
  /** Which revision this server uses. */
  @operationId("getRevisionState") @get getRevisionState():
    | RevisionState
    | OtherError;
}
