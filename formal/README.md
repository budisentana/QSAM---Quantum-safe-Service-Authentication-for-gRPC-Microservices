# formal

Symbolic model of QSAM (experiment QSAM6).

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
