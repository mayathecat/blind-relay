"""A monthly Lightsail budget that emails the admin (docs/specs/relay-alerts-spec.md).

Its own stack, in us-east-1: CloudFormation has no budgets in the relay's region.
Lightsail alarms can't add up a month, so transfer beyond the bundle's allowance
is caught here, as cost.
"""

from aws_cdk import Environment, Stack
from aws_cdk import aws_budgets as budgets
from constructs import Construct

REGION = "us-east-1"
# A little above the bundle's price ($5) plus snapshots: about 20 GB of extra
# transfer. Change it with BUNDLE in relay_stack.py.
BUDGET_USD = 7


class BudgetStack(Stack):
    def __init__(
        self,
        scope: Construct,
        construct_id: str,
        *,
        env: Environment,
        alert_email: str,
    ) -> None:
        super().__init__(scope, construct_id, env=env)

        budgets.CfnBudget(
            self,
            "Budget",
            budget=budgets.CfnBudget.BudgetDataProperty(
                budget_name="relay-lightsail",
                budget_type="COST",
                time_unit="MONTHLY",
                budget_limit=budgets.CfnBudget.SpendProperty(
                    amount=BUDGET_USD, unit="USD"
                ),
                cost_filters={"Service": ["Amazon Lightsail"]},
            ),
            notifications_with_subscribers=[
                budgets.CfnBudget.NotificationWithSubscribersProperty(
                    notification=budgets.CfnBudget.NotificationProperty(
                        notification_type="ACTUAL",
                        comparison_operator="GREATER_THAN",
                        threshold=100,
                        threshold_type="PERCENTAGE",
                    ),
                    subscribers=[
                        budgets.CfnBudget.SubscriberProperty(
                            subscription_type="EMAIL", address=alert_email
                        )
                    ],
                )
            ],
        )
