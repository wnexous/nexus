# The model that reads meaning, for the search of the files: EmbeddingGemma
# 300M, served by llama.cpp on an OpenAI-compatible /v1/embeddings route.
#
# It is for the private network only: publish no port. LLAMA_API_KEY, if set,
# is the key it asks for: give the same to Nexus as EMBEDDINGS_KEY, with
# EMBEDDINGS_URL=http://<this service>:8080/v1. The model, some 330 MB, is
# downloaded at the first start into /root/.cache: keep that in a volume.
# It needs about 0.5 GB of RAM, and embeds a passage in about a second on
# two old cores. Its licence is Google's Gemma terms.
FROM ghcr.io/ggml-org/llama.cpp@sha256:6b0fd6310fcc703a1a28159848a4c34f4342b739c0bbe3d6ad681ed9b561faca
CMD ["-hf", "ggml-org/embeddinggemma-300M-GGUF", "--embedding", "--host", "0.0.0.0", "--port", "8080", "-t", "2", "-c", "2048", "-b", "2048", "-ub", "2048"]
