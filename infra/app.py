import os
import sys

import aws_cdk as cdk

from stacks import budget_stack, relay_stack


def env(name: str) -> str:
    """A required setting from the environment (.env.example): never in the repo."""
    value = os.environ.get(name, "")
    if not value:
        sys.exit(f"Set {name} (see .env.example).")
    return value


alert_email = env("ALERT_EMAIL")
region = os.environ.get("RELAY_REGION") or relay_stack.DEFAULT_REGION

app = cdk.App()
relay_stack.RelayStack(
    app,
    "Relay",
    env=cdk.Environment(region=region),
    alert_email=alert_email,
    domain=env("RELAY_DOMAIN"),
    zone_id=env("RELAY_ZONE_ID"),
)
budget_stack.BudgetStack(
    app,
    "RelayBudget",
    env=cdk.Environment(region=budget_stack.REGION),
    alert_email=alert_email,
)
app.synth()
