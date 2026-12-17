import aws_cdk as cdk

from stacks.relay_stack import REGION, RelayStack

app = cdk.App()
RelayStack(app, "Relay", env=cdk.Environment(region=REGION))
app.synth()
