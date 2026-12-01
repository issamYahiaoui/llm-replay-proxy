"""Replays examples/tapes through the OpenAI Python SDK.

Start the proxy first: tape serve --mode replay --tapes examples/tapes
"""

import os

from openai import OpenAI

ANSWER = "Tape records the stream once and replays every chunk exactly as it arrived."
TAPE_URL = os.environ.get("TAPE_URL", "http://127.0.0.1:8787")


def test_streamed_answer_replays_from_tape() -> None:
    # Replay needs no real key: the proxy never forwards in replay mode.
    client = OpenAI(base_url=f"{TAPE_URL}/v1", api_key="sk-replay-only", max_retries=0)
    stream = client.chat.completions.create(
        model="example-model",
        messages=[{"role": "user", "content": "What does Tape do?"}],
        stream=True,
    )
    deltas = [chunk.choices[0].delta.content or "" for chunk in stream if chunk.choices]
    assert "".join(deltas) == ANSWER
    assert len(deltas) == len(ANSWER.split()) + 2  # role chunk, one per word, stop chunk
