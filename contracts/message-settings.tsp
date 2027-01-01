import "@typespec/http";
import "@typespec/openapi";
import "./common.tsp";

using TypeSpec.Http;
using TypeSpec.OpenAPI;

/**
 * Internal call of Rspamd to `smtp-access`, for each message. No proxy exposes it.
 *
 * - `smtp-access`, port 8080. Only `content-filter` may call it.
 * - The mesh checks the caller by its workload identity (`AuthorizationPolicy`). A NetworkPolicy also limits it.
 * - After each answer other than `200`, Rspamd has no symbol `F2_SETTINGS`, and the sender gets `451 4.3.0`.
 */
@service(#{ title: "Scrollout F2 message settings" })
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
@server("http://smtp-access:8080", "Inside the cluster")
@tagMetadata("messages", #{ description: "Settings for one message" })
@useAuth(NoAuth)
namespace ScrolloutF2.MessageSettings;

/** Rspamd leaves out a field without a value. */
model MessageEnvelope {
  /** The first header `X-F2-Revision` of the message, as Rspamd reads it. A correct one is a `RevisionNumber` in decimal digits. */
  revision?: string;

  /** Each recipient of the SMTP transaction. */
  recipients?: string[];
}

model Actions {
  /** The limit of the spam level minus 0.000001, because Rspamd adds the weights as binary numbers. */
  @minValueExclusive(0) reject: float64;
}

model MessageSettings {
  actions: Actions;

  /** Rspamd rejects a message for now if it does not find this symbol. */
  @minItems(1) @maxItems(1) symbols: "F2_SETTINGS"[];
}

/** The body is no JSON object with these fields, or has more than 1 MiB. */
model Malformed {
  @statusCode _: 400;
  ...ProblemBody;
}

/** Type `domains-not-in-revision`: no recipient, more than one domain, or a domain that is not in this revision. */
model DomainsNotInRevision {
  @statusCode _: 409;
  ...ProblemBody;
}

@route("/messageSettings")
@tag("messages")
interface Messages {
  /** The settings of the revision with which the message started. `404`: this server does not have the revision. */
  @operationId("getMessageSettings") @post getMessageSettings(
    @body envelope: MessageEnvelope,
  ): MessageSettings | Malformed | NotFound | DomainsNotInRevision | OtherError;
}
