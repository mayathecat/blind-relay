"""The relay's infrastructure: one Lightsail instance with a static IP.

CDK creates the infrastructure only; scripts/deploy.sh sets up the instance.
"""

from aws_cdk import CfnOutput, Environment, RemovalPolicy, Stack
from aws_cdk import aws_lightsail as lightsail
from constructs import Construct

REGION = "eu-south-2"  # Spain
INSTANCE_NAME = "relay"  # scripts/deploy.sh uses these names
STATIC_IP_NAME = "relay-ip"
BLUEPRINT = "ubuntu_24_04"
BUNDLE = "nano_3_0"  # $5, public IPv4; never an IPv6-only bundle


def open_to_all(port: int) -> lightsail.CfnInstance.PortProperty:
    return lightsail.CfnInstance.PortProperty(
        from_port=port,
        to_port=port,
        protocol="tcp",
        cidrs=["0.0.0.0/0"],
        ipv6_cidrs=["::/0"],
    )


class RelayStack(Stack):
    def __init__(
        self, scope: Construct, construct_id: str, *, env: Environment
    ) -> None:
        super().__init__(scope, construct_id, env=env)

        instance = lightsail.CfnInstance(
            self,
            "Instance",
            instance_name=INSTANCE_NAME,
            blueprint_id=BLUEPRINT,
            bundle_id=BUNDLE,
            # Port 22 stays closed; deploy.sh opens it to the admin's IP.
            networking=lightsail.CfnInstance.NetworkingProperty(
                ports=[open_to_all(80), open_to_all(443)],
            ),
        )

        static_ip = lightsail.CfnStaticIp(
            self,
            "StaticIp",
            static_ip_name=STATIC_IP_NAME,
            attached_to=instance.ref,  # Ref is the instance name; also orders creation
        )
        # Kept if the stack is deleted, so the address never changes by accident.
        static_ip.apply_removal_policy(RemovalPolicy.RETAIN)

        CfnOutput(self, "StaticIpAddress", value=static_ip.attr_ip_address)
