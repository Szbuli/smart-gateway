FROM python:3.9-bookworm AS builder

RUN pip install pipenv

ENV CFLAGS="-fcommon"

ENV PIPENV_VENV_IN_PROJECT=1
ADD Pipfile.lock Pipfile /usr/src/

WORKDIR /usr/src

RUN pipenv sync

FROM python:3.9-slim-bookworm AS runtime

ARG VERSION=dev
ENV APP_VERSION=$VERSION

RUN mkdir -v /usr/src/.venv

COPY --from=builder /usr/src/.venv/ /usr/src/.venv/
ENV PATH="/usr/src/.venv/bin:$PATH"

ADD src /usr/src/

WORKDIR /usr/src/

CMD ["python", "main.py"]