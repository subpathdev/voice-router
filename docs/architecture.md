# Architecture

```mermaid
flowchart LR
    client["Client"] -->|"POST /v1/audio/speech"| httpapi["internal/httpapi"]
    httpapi --> speech["internal/speech<br/>sentences, language runs"]
    speech -->|Detector| lingua["internal/lingua"]
    speech -->|Synthesizer| speaches["internal/speaches"] --> backend["speaches, Piper voices"]
    httpapi -->|Encoder| wav["internal/wav"]
```

The text is cut into sentences, each sentence's language is detected offline, neighbouring sentences in one language are spoken in one call, and the pieces are joined with a short pause where the language changes. A short or uncertain sentence keeps the fallback language. Text and audio go only to speaches and are not logged.
