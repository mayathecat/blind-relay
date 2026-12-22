import aws_cdk as cdk
from aws_cdk.assertions import Template

from stacks.budget_stack import REGION, BudgetStack

EMAIL = "admin@example.com"


def test_budget_emails_when_lightsail_costs_more_than_7_usd() -> None:
    app = cdk.App()
    stack = BudgetStack(
        app, "RelayBudget", env=cdk.Environment(region=REGION), alert_email=EMAIL
    )
    resources = Template.from_stack(stack).to_json()["Resources"]
    assert REGION == "us-east-1"
    assert [r["Type"] for r in resources.values()] == ["AWS::Budgets::Budget"]
    props = next(iter(resources.values()))["Properties"]
    assert props["Budget"] == {
        "BudgetName": "relay-lightsail",
        "BudgetType": "COST",
        "TimeUnit": "MONTHLY",
        "BudgetLimit": {"Amount": 7, "Unit": "USD"},
        "CostFilters": {"Service": ["Amazon Lightsail"]},
    }
    assert props["NotificationsWithSubscribers"] == [
        {
            "Notification": {
                "NotificationType": "ACTUAL",
                "ComparisonOperator": "GREATER_THAN",
                "Threshold": 100,
                "ThresholdType": "PERCENTAGE",
            },
            "Subscribers": [{"SubscriptionType": "EMAIL", "Address": EMAIL}],
        }
    ]
