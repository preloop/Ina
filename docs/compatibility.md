# Local model servers and capacity

`ina start` and `ina pentest` share one way of finding a model server, checking what a machine can load and helping with an installation. It covers servers that receive prompts. It has nothing to do with the hosts that dynamic checks may contact, see [remote model servers and remote targets](pentest.md#remote-model-servers-and-remote-targets).

## Discovery

Ina sends `GET` requests to the default ports of common servers on `127.0.0.1`: Ollama (11434), LM Studio (1234), llama.cpp, LocalAI and MLX LM (8080), vLLM (8000), SGLang (30000), Text generation web UI (5000), KoboldCpp (5001) and GPT4All (4891).

It also reads the process list and the listening sockets, so that a known server on another port is found. Linux uses `/proc`. macOS uses `ps` and `lsof`. Only the loopback addresses of known server programs are contacted. Command lines are compared with a fixed list and never shown, because they can hold keys.

The output lists what was checked, what was found and what could not be seen. The scan changes nothing, takes at most a few seconds and uses no elevated privileges. That has limits:

- Linux hides the sockets of another user's process. Ina then uses the listening addresses that belong to the same service account, except for root. macOS shows no address in that case.
- A server in a container is found on a published standard port only.
- A server that listens on one network address only is named but not contacted.
- A loopback port can be a tunnel or a proxy to another machine. Ina cannot tell. It leaves out LiteLLM and other proxies that commonly forward to hosted models.

`ina pentest` asks before the scan. The full-screen `ina start` scans while it opens. The plain one asks first.

## APIs

Ollama is used through its own API. Everything else needs the OpenAI-compatible `GET /v1/models` and `POST /v1/chat/completions` with a JSON schema. Ina sends no key and reports a server that asks for one. Answers are untrusted in both cases and pass the same checks. Hidden reasoning is turned off where the server is known to support that, because it would use up the bounded answer.

## Remote servers

When nothing is found, Ina asks for the URL of a remote server. It says what that server receives, asks for a yes every time, and `--yes` never gives it. Allowed are HTTPS URLs, and plain HTTP to a private network (`10/8`, `172.16/12`, `192.168/16`, `fc00::/7`, and `100.64/10`, which VPN overlays use). The address behind a name is checked on every connection. For any other server use HTTPS or an SSH tunnel:

```sh
ssh -N -L 127.0.0.1:21434:127.0.0.1:11434 model-host
```

Then enter `http://127.0.0.1:21434`. A loopback address given as a remote server is treated as remote in questions and reports.

## Capacity

Ina rates each published variant of the default model `qwen4:35b-a3b` in layers:

| Rating | Meaning |
| --- | --- |
| fits on the GPU | weights, an 8K context and the runtime fit in GPU memory |
| partial offload | GPU and system memory together are enough, with the share on the GPU |
| CPU only | no GPU memory, but enough system memory. Slow |
| will not fit | with the estimated shortfall |
| unknown | with the reason, for example GPU memory that could not be read |

Every variant is rated twice when the numbers differ: for the whole machine, and with the memory that is free now. Ratings are estimates. They never disable a choice or a download, and only a real load shows the result.

- The need is the download size plus 8%, at least 1.5 GiB more. Actual use depends on the runtime and the context.
- GPU memory comes from `nvidia-smi` or the Linux graphics driver, for the best single GPU. Several GPUs are not added up.
- On Apple silicon the GPU is assumed to use three quarters of unified memory. Free memory is estimated from free and inactive pages.
- System memory comes from `/proc/meminfo` or `sysctl`, less a reserve for the system.
- Free disk is read where Ollama normally keeps models, or at `OLLAMA_MODELS` when Ina runs with that variable.
- The Ollama API reports no memory or disk of its machine. For a remote server the rating is unknown. Ina adds how much GPU memory the loaded models use there.

With your consent Ina reads current variants and sizes from `ollama.com` and `registry.ollama.ai`. Those requests contain only the model name. Otherwise it uses a built-in table, read on 2026-12-25:

| Variant | Download | Runs on |
| --- | --- | --- |
| `35b-a3b` (Q4_K_M) | 37.0 GB | all platforms |
| `35b-a3b-nvfp4` | 35.9 GB | Apple silicon |
| `35b-a3b-dflash2-nvfp4` | 36.7 GB | Apple silicon |
| `35b-a3b-gguf-bf16` | 113.7 GB | all platforms |
| `35b-a3b-mlx-bf16` | 113.7 GB | Apple silicon |

No published variant fits in 24 GB of GPU memory. A machine with such a GPU needs partial offload and enough free system memory. Smaller builds by other publishers exist. Ina does not recommend them, but uses one that you installed.

## Downloads and installation

A missing model leads to the capacity report and an offer to pull the recommended variant through the Ollama server, with size and destination. A missing server leads to the [official Ollama instructions](https://ollama.com/download). Outside the full-screen view Ina can run the official installer. Each needs its own yes and defaults to no. `--yes` never answers these questions, and without a person at the terminal they are not asked.

## Selection

An eligible model that is already loaded is the default. Other installed models stay selectable. Cloud-backed and embedding models are left out. Discovery performs no inference. A loaded model may still have insufficient context or return an invalid answer. After a review with Ollama, Ina reports where the server placed the model in memory.
