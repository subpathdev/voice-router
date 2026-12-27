# voice-router

An OpenAI-compatible text-to-speech endpoint (`POST /v1/audio/speech`) in front of speaches that reads each sentence with the voice of its language.

| Page | What it answers |
| :--- | :--- |
| [Architecture](architecture.md) | How a request is split and spoken |
| [Running it](operations.md) | Configuration, login, metrics, tests |

The contract is [`api/openapi.yaml`](https://github.com/subpathdev/voice-router/blob/main/api/openapi.yaml); more detail is in the [README](https://github.com/subpathdev/voice-router/blob/main/README.md).
