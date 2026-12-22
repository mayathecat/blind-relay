import os
import sys

import aws_cdk as cdk

from stacks import budget_stack, relay_stack

# The admin's address for alerts: private, so never in the repo.
alert_email = os.environ.get("ALERT_EMAIL", "")
if not alert_email:
    sys.exit("Set ALERT_EMAIL to the address that gets the relay's alerts.")

app = cdk.App()
relay_stack.RelayStack(
    app,
    "Relay",
    env=cdk.Environment(region=relay_stack.REGION),
    alert_email=alert_email,
)
budget_stack.BudgetStack(
    app,
    "RelayBudget",
    env=cdk.Environment(region=budget_stack.REGION),
    alert_email=alert_email,
)
app.synth()
