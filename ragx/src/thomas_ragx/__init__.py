import os

from thomas_ragx.platform.litellm_policy import apply_litellm_policy

# LiteLLM reads its policy while it is first imported, and several modules import it at the top. Every ragx
# module runs this file first, so no entry point can get the order wrong.
apply_litellm_policy(os.environ)
