<h1 align="center"> Soteria </h1>

<p align="center">
    <img src="./.github/assets/logo.jpg" height="250px">
</p>

<p align="center">
    <img alt="GitHub Workflow Status" src="https://img.shields.io/github/actions/workflow/status/snapp-incubator/soteria/test.yaml?logo=github&style=for-the-badge">
    <img alt="Codecov" src="https://img.shields.io/codecov/c/github/snapp-incubator/soteria?logo=codecov&style=for-the-badge">
    <img alt="GitHub repo size" src="https://img.shields.io/github/repo-size/snapp-incubator/soteria?logo=github&style=for-the-badge">
    <img alt="GitHub tag (with filter)" src="https://img.shields.io/github/v/tag/snapp-incubator/soteria?style=for-the-badge&logo=git">
    <img alt="GitHub go.mod Go version (subdirectory of monorepo)" src="https://img.shields.io/github/go-mod/go-version/snapp-incubator/soteria?style=for-the-badge&logo=go">
</p>

## Introduction

Soteria is responsible for Authentication and Authorization of every request sent to [EMQ](https://github.com/emqx/emqx/).
The following configuration in [HOCON](https://github.com/lightbend/config/blob/master/HOCON.md)
format, configure EMQ to use HTTP Service for Authentication and Authorization.

```hocon
{
    mechanism = password_based
    backend = http
    enable = true

    method = post
    url = "http://127.0.0.1:8080/v2/auth"
    body {
        username = "${username}"
        password = "${password}"
        token = "${username}"
        clientid = "${clientid}"
    }
    headers {
        "Content-Type" = "application/json"
        "X-Request-Source" = "EMQX"
    }
}
```

```hocon
{
    type = http
    enable = true

    method = post
    url = "http://127.0.0.1:32333/v2/acl"
    body {
        username = "${username}"
        topic = "${topic}"
        action = "${action}"
    }
    headers {
        "Content-Type" = "application/json"
        "X-Request-Source" = "EMQX"
    }
}

```

We are using the [Authentication HTTP Service](https://www.emqx.io/docs/en/v5.2/access-control/authn/http.html)
and [Authorization HTTP Service](https://www.emqx.io/docs/en/v5.2/access-control/authn/http.html)
plugins of EMQ for forwarding these requests to Soteria and doing Authentication and Authorization.
EMQ has caching mechanism, but it sends requests almost for each Publish message to Soteria.
PS: On Subscribe we have only one message from client that need authorization and other messages are coming from server.

## Architecture

![arch](docs/arch.png)

## Support Vendors

Soteria supports having multiple vendors at the same time.
Means you can use single cluster for multiple companies at the same time and validate their tokens
and control accesses.

### Vendor Configuration

```yaml
company: "<<company_name>>"
driver_salt: ""
passenger_salt: ""
passenger_hash_length: 15
driver_hash_length: 15
allowed_access_types: ["pub", "sub"]
keys:
  iss-0: "key-value"
  iss-1: "key-value"
iss_entity_map:
  0: "entity-0"
  1: "entity-1"
  default: "default-entity"
iss_peer_map:
  0: "peer-0"
  1: "peer-1"
  default: "default-peer"
jwt:
  iss_name: "iss"
  sub_name: "sub"
  signing_method: "RS512"
topics:
  - topic1
  - topic2
  - ...
```

### HashID Manager

`driver_salt`,`passenger_salt`, `passenger_hash_length`, `driver_hash_length` are used for HashIDManager.
This component only works for passenger and driver issuers.

### Keys

The following is a mapping that associates vendors (companies) with the keys used for opening JWT tokens.
If symmetrical keys are utilized, it is important to use their base64 representation.
It should also be noted that Soteria only requires public keys in cases where asymmetrical keys are employed.

### Secrets

Keys and hash-id salts can be kept apart from the configuration, in the optional file `secrets.yml` next to `config.yml`.
Soteria adds them to the vendor with the same company, over the values in `config.yml`, and does not start when no vendor has that company or a salt has no entry in the vendor's `hashid_map`.
The configuration that Soteria prints at start never shows keys or salts.

```yaml
<<company_name>>:
  keys:
    system: "base64-encoded-key"
  salts:
    0: "driver-salt"
    1: "passenger-salt"
```

In the Helm chart, put this file in a Secret under the key `secrets.yml` and set `existingSecret` to its name.

### IssEntityMap & IssPeerMap

These two configuration map iss to entity and peer respectively.

**Note**: default case is `required`

```yaml
iss_entity_map:
  0: "driver"
  1: "passenger"
  default: "none"
iss_peer_map:
  0: "passenger"
  1: "driver"
  default: "none"
```

In the example above, we have two maps for entity & peer maps. As it's clear for **entity** structure **0** and **1** is mapped to **driver** and **passenger**, respectively. Vice Versa, for peer structure it can be seen that **1** and **0** is mapped to **driver** and **passenger**. We have also the **default** key for both two cases.

In the topic example, we have an accesses section in which **0** is mapped to **2** and **1** is mapped to **-1** which can be interpreted as a map from **IssEntity's Keys** to **Access Types**. In the other words this structure means:

- **Driver** has a **Pub** access on topic
- **Passenger** has a **None** access on topic (No Access)

### JWT

This is the JWT configuration. `iss_name` and `sub_name` are the name of issuer
and subject in the JWT token's payload respectively.

`signing_method` is the method that is used to sign the JWT token.
Here are list of different signing methods

- ES384
- RS512 \*
- PS512
- RS384 \*
- HS256 \*
- HS384 \*
- RS256 \*
- PS384
- ES256
- ES512
- EdDSA
- HS512 \*
- PS256
- ML-DSA-44 \*
- ML-DSA-65 \*
- ML-DSA-87 \*
  **Note**: only the methods with `*` are supported for now.

ML-DSA is the post-quantum signature scheme of FIPS 204, with the algorithm names of [RFC 9964](https://www.rfc-editor.org/rfc/rfc9964). Its keys are public keys in PEM (`BEGIN PUBLIC KEY`), and a key must be of the same kind as `signing_method`. With OpenSSL 3.5 or later, a pair is made like this:

```bash
openssl genpkey -algorithm ML-DSA-65 -out private.pem
openssl pkey -in private.pem -pubout -out public.pem
```

An ML-DSA signature is 2,420 to 4,627 bytes, against 256 bytes for RS512 with a 2048-bit key, so the MQTT broker and every proxy in front of the validator must accept a longer token. A vendor of type `auto` needs no change of its configuration: the validator checks the signature, and soteria reads the claims of an ML-DSA token as it does for the other methods.

### Tenants

One vendor can serve several tenants, each with its own topic prefix. Without these two keys, a vendor has no tenants and ignores what a client asks for.

```yaml
default_tenant: "tenant-a"
tenant_prefix_map:
  tenant-a: "tenant-a"
  tenant-b: "b"
topics:
  - type: driver_location
    template: ^{{TenantPrefix .tenant}}/driver/{{.sub}}/location$
```

- On `/v2/auth`, a client names its tenant in `tenantID`, or in `password` when there is no `tenantID`. For a vendor of type `auto`, a tenant that is in `tenant_prefix_map` goes to the validator in the `X-Tenant-Id` header.
- A tenant whose tokens have keys of their own can have its own validator, in `validator.tenant_urls`. Its logins go only there, and every other login goes to `validator.url`.
- The answer of a successful `/v2/auth` has the tenant in `client_attrs.tenantID`. EMQX keeps it with the session, so its authorization body can send `"tenantID": "${client_attrs.tenantID}"`.
- On `/v2/acl`, the broker names the tenant in `tenantID`, and `.tenant` in a topic template is that tenant.
- A tenant that is empty or not in `tenant_prefix_map` becomes `default_tenant`, and no header goes to the validator. A `tenant` claim in the token does not choose the tenant.

`tenantID` on `/v2/acl` decides which prefix a client may use, so the broker must take it from the client's session after the login, and not from something that a client can change later.

### Topic Configuration

```yaml
type: "<<Name>>"
template: "<<regex template>>"
hash_type: 0|1
accesses:
  iss-0: "<<access>>"
  iss-1: "<<access>>"
```

### Template

Topic template is a string consist of [Variables](##Available_Variables) and [Functions](##Available_Functions)
and regular expressions.

Variables and Function are replaced first, and then the whole template will compile as a regular expression.
The end result will be compared against the requested topic.

#### Example

This is template topic given in `vendor:topics[#]:template`.

```yaml
- type: driver_location
  template: ^{{.company}}/driver/{{.sub}}/location$
  accesses:
    0: "2"
    1: "-1"
```

```regex
^{{.company}}/driver/{{HashID .hashType .sub (IssToSnappID .iss)}}/location/[a-zA-Z0-9-_]+$
```

After parsing the template we get something like this

```regex
// company=snapp
// hashType=0
// sub=D96ZbvJakLp4PYd
// iss=0
^snapp/driver/D96ZbvJakLp4PYd/location/[a-zA-Z0-9-_]+$
```

Now if the requested topic match the created topic it is considered as a valid topic for that particular user.

```text
requested_topic: snapp/driver/D96ZbvJakLp4PYd/location/23fw49vxd
created_topic_regex: ^snapp/driver/D96ZbvJakLp4PYd/location/[a-zA-Z0-9-_]+$
```

#### Available Variables

These are the variables available to use in the topic templates.

- `iss`
  issuer obtained from JWT token
- `sub`
  subject obtained from JWT token
- `hashType`
  Hash type field defined in topic template configuration

  | HashType | Value |
  | -------- | ----- |
  | HashID   | 0     |
  | MD5      | 1     |

- `company`
  company field defined in vendor configuration

#### Available Functions

These are the function available to use in the topic templates.

- `IssToEntity(iss string) string`
  convert `iss` obtained from JWT token to defined entity in `issEntityMap`
- `IssToPeer(iss string) string`
  convert `iss` obtained from JWT token to define peer in `issPeerMap`
- `IssToSnappID(iss string) string`
  convert `iss` obtained from JWT token to `snappid.audience`
- `HashID(hashType int, sub string, snappID snappid.audience)`
  generated `hashID` for the given `subject` base on the `hashType` and `snappid.audience`

**Note**: `snappid.audience` only is available for issuer 0 and 1 which are for driver and passenger respectively.

#### Accesses

List of all types of access on a topic.

| Access              | Value |
| ------------------- | ----- |
| Subscribe           | 1     |
| Publish             | 2     |
| Subscribe & Publish | 3     |
| None                | -1    |

#### Suggested Issuers

Use any value for issuer but if you have an entity called `Driver` or `Passenger`,
we recommend use the following issuers for them.

| Issuer    | Value |
| --------- | ----- |
| Driver    | 0     |
| Passenger | 1     |
