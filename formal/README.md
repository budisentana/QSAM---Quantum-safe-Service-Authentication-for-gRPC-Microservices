# formal

Symbolic model of QSAM (experiment QSAM6).

## Results

Tamarin 1.12.0, Maude 3.5.1, single-threaded, 3.5 GB heap cap.

| Theory | Lemma | Result | Time | Steps |
| --- | --- | --- | ---: | ---: |
| handshake | `executable` | verified | 6s | 11 |
| handshake | `tls_exporter_binding` | verified | 1s | 2 |
| handshake | `secrecy_channel_key` | verified | 75s | 447 |
| handshake | `secrecy_channel_key_B` | verified | 34s | 338 |
| handshake | `injective_agreement_B_to_A` | verified | 333s | 1368 |
| handshake | `forward_secrecy` | verified | 59s | 447 |
| handshake | `forward_secrecy_B` | verified | 14s | 111 |
| bauth | `executable_bauth` | verified | 3s | 11 |
| bauth | `executable_two_calls` | verified | <1s | 12 |
| bauth | `agreement_A_to_B` | verified | 72s | 382 |
| bauth | `channel_binding` | verified | 22s | 150 |
| rpc | `executable_rpc` | verified | 1s | 8 |
| rpc | `composition_session_exists` | verified (vacuous) | <1s | 7 |
| rpc | `key_secret` | verified | 1s | 3 |
| rpc | `channel_binding` | verified | <1s | 13 |

Times for the forward secrecy and rpc lemmas were measured on a
different machine from the others (Maude 3.2).

Both directions of authentication, key secrecy on both sides, forward
secrecy, first-call channel binding and TLS exporter binding are proved
over the real handshake with real derived keys. Channel binding for
every later call is proved in `rpc`, over an abstract handshake.

Forward secrecy holds on A's side with no assumption about TLS, because
A completes only after a correct `conf_B`. On B's side it needs an
honest TLS connection: without the `TlsHonest` premise Tamarin finds an
attack (the peer is the adversary, who later opens `ct_A` with a
revealed `dk_A`). In both cases the protection comes from the TLS
exporter; the long-term KEM keys give none by themselves.

### What is not covered

The `bauth` theory models the real handshake followed by **any number
of calls** per channel; `executable_two_calls` confirms that B can
accept two different calls on one channel. Session state after the
handshake is persistent (`!StA2`, `!StB1`). That allows every
behaviour of a looping state machine, so the safety lemmas hold for
it, and it is what lets the proofs close: with linear state consumed
and re-created by each call, the combined model did not terminate.

Replay protection (spec Section 5.3) is not proved. `bauth` has no
replay window, and the `rpc` theory assumes one through the `NoReplay`
restriction; replay protection rests on the window implementation and
its unit tests. Rekeying and the server-enforced limits are not
modelled. The `rpc` theory, over an abstract handshake, is kept for
reference; `bauth` now supersedes it. `composition_session_exists` is
vacuous by construction.

Reproduce with `bash formal/run.sh`.

## Why the model is split in two

`qsam.spthy` models the handshake and the per-RPC layer together. It
does not terminate within a reasonable budget: there the session id and
the channel key are deep derived terms, and they appear nested inside
every per-RPC MAC pattern, so each unification drags the whole key
schedule with it. Even finding one honest trace exhausted 3.5 GB.

The two layers are therefore analysed separately and composed, which is
standard practice for a key exchange plus a record layer:

- `qsam-handshake.spthy` proves the handshake delivers a channel key
  that is fresh, secret while neither peer's long-term key nor its
  credential is compromised, and injectively agreed.
- `qsam-bauth.spthy` adds any number of calls to the handshake, with
  persistent session state, which lets B's authentication of A and the
  binding of every call be proved over the real derived keys.
- `qsam-rpc.spthy` abstracts the handshake to a fresh key and adds
  unbounded calls and the replay window, proving channel binding for
  every call.

Dropping the per-RPC rules from the handshake theory is sound for its
properties: those rules only consume session state and emit MACs
under the channel key, a MAC cannot reveal its key in this symbolic
theory, and nothing from that layer feeds back into the handshake.

`qsam.spthy` is kept for reference.

## Tuning notes

Two things mattered, in case anyone reproduces this:

- Tamarin proves in parallel by default and each worker holds its own
  share of the constraint system, so `-N1` cut peak memory
  substantially. `ulimit -v` is the wrong tool: the Haskell runtime
  reserves a large address space at startup and dies immediately.
- A rule that binds a variable by pattern matching which the prover
  cannot derive -- here an earlier forgery rule matching `In(kempk(sk))`
  -- makes the search open-ended. Tamarin reports this as a
  wellformedness warning, which `run.sh` now prints before proving.

`qsam.spthy` models the channel handshake (spec Section 4) and per-RPC
authentication (Section 5) for the [Tamarin
prover](https://tamarin-prover.github.io/), in the Dolev-Yao model.

## What is modelled

| Protocol element | Model |
| --- | --- |
| ML-KEM-768 | Perfect IND-CCA KEM: `encap`/`decap`, shared secret = encapsulation randomness |
| Issuer signature | Idealised signature (Tamarin `signing` builtin), so the result covers every issuer in QSAM5 |
| HKDF, HMAC | Free function symbols `kdf/2`, `mac/2` |
| TLS | A fresh exporter secret per session, and nothing else: no confidentiality, no integrity, no peer authentication |
| Replay window (Section 5.3) | `NoReplay` restriction: one sequence number per channel |

QSAM messages travel on the public network, so the results hold even
where the transport certificate authenticates infrastructure rather
than the service identity.

The adversary controls the network, may be one endpoint of a TLS
session, and may compromise any service's decapsulation key or the
issuer's signing key.

## Lemmas

| Lemma | Claim |
| --- | --- |
| `executable` | An honest run completes and one call is accepted (sanity check) |
| `secrecy_channel_key` | The channel key stays secret while both peers' keys and the issuer are uncompromised |
| `injective_agreement_B_to_A` | A agrees injectively with B on the transcript (explicit, from `conf_B`) |
| `injective_agreement_A_to_B` | B agrees with A on the transcript (implicit, on the first valid tag) |
| `channel_binding` | A tag B accepts was sent by A in the same session, for the same method and sequence number |
| `tls_exporter_binding` | One channel key never arises under two TLS exporters |

Key-compromise impersonation is not claimed; the comment at the end of
`qsam.spthy` says why.

## Running it

Tamarin needs `maude` and `graphviz`:

```
sudo apt install maude graphviz
```

Then install a Tamarin release binary (no sudo needed):

```
mkdir -p ~/bin && cd ~/bin
# download the Linux tarball from
#   https://github.com/tamarin-prover/tamarin-prover/releases
# and extract tamarin-prover into ~/bin, then:
export PATH=$HOME/bin:$PATH
tamarin-prover --version
```

Parse and well-formedness check only (seconds):

```
tamarin-prover formal/qsam.spthy
```

Prove one lemma at a time, inside a memory cap. Tamarin can exhaust
system memory and get killed by the OOM killer; `ulimit -v` makes it
fail cleanly instead (the value is in kilobytes, so 4000000 is about
4 GB -- set it well below total RAM).

```
( ulimit -v 4000000; tamarin-prover --prove=executable formal/qsam.spthy )
```

Work up in this order, cheapest first: `executable`,
`tls_exporter_binding`, `secrecy_channel_key`, `channel_binding`,
`injective_agreement_B_to_A`, `injective_agreement_A_to_B`.

Proving all six in one run compounds their memory use and hides which
lemma is responsible, so do that only once they pass individually:

```
tamarin-prover --prove formal/qsam.spthy --output=formal/qsam.proof
```

Explore interactively in a browser when a lemma does not terminate:

```
tamarin-prover interactive formal/
```

If a lemma does not terminate, the usual remedies are a `sources` lemma
for partial deconstructions and a proof oracle; add either here and
record what was needed.
