FROM ghcr.io/astral-sh/uv:0.12.22 AS uv

FROM python:3.13.16-slim AS build
COPY --from=uv /uv /usr/local/bin/uv
ENV UV_COMPILE_BYTECODE=1 UV_LINK_MODE=copy
WORKDIR /app
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
COPY src ./src
RUN uv sync --frozen --no-dev

FROM python:3.13.16-slim
RUN useradd --uid 10001 --create-home sample
# Root-owned and read-only for the app user: a compromised process cannot rewrite its own code.
COPY --from=build /app /app
ENV PATH="/app/.venv/bin:$PATH" PYTHONDONTWRITEBYTECODE=1
WORKDIR /app
USER sample
EXPOSE 8100
CMD ["uvicorn", "sample_app.main:app", "--host", "0.0.0.0", "--port", "8100", "--log-level", "info"]
