# Local model compatibility

Memory readings describe current conditions. They never disable the model picker or a download. Apple unified memory availability is estimated from free and inactive pages. Linux reports an individual GPU. Neither figure establishes whether inference will succeed.

After permission to inspect the chosen Ollama server, Ina compares the installed list with the running list and checks model metadata for text completion support. It defaults to a confirmed eligible running model and leaves other installed models selectable. If the running list or metadata is unavailable, the installed list still works. Downloading the optional default requires an explicit choice on local Ollama and a separate confirmation.

Discovery performs no inference. Each ranking asks for consent to send control IDs and states. Results are validated against the supplied IDs. A loaded model may still have insufficient context or return an invalid ranking.
