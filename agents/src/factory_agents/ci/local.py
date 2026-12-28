"""CI runner entrypoint: `python -m factory_agents.ci.local`. Same HTTP contract as the agent runtime."""
from __future__ import annotations

import logging
import os

from factory_agents.ci.handler import handle
from factory_agents.kit.http_runtime import make_server
from factory_agents.kit.process import not_dumpable


def main() -> None:
    not_dumpable()
    logging.basicConfig(level=os.environ.get("LOG_LEVEL", "INFO"), format="%(asctime)s %(levelname)s %(name)s %(message)s")
    port = int(os.environ.get("PORT", "8080"))
    srv = make_server(handle, port=port, token_digest=None)  # reachable from factoryd only (spec 298)
    logging.getLogger(__name__).info("ci-runner listening on :%d", port)
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        srv.server_close()


if __name__ == "__main__":
    main()
