from typing import Any

import aws_cdk as cdk
import pytest
from aws_cdk.assertions import Template

from stacks.relay_stack import REGION, RelayStack


@pytest.fixture(scope="module")
def template() -> Template:
    app = cdk.App()
    stack = RelayStack(app, "Relay", env=cdk.Environment(region=REGION))
    return Template.from_stack(stack)


def only(template: Template, resource_type: str) -> dict[str, Any]:
    resources = template.find_resources(resource_type)
    assert len(resources) == 1
    return dict(next(iter(resources.values())))


def test_region_is_spain() -> None:
    assert REGION == "eu-south-2"


def test_instance_is_ubuntu_lts_on_an_ipv4_bundle(template: Template) -> None:
    props = only(template, "AWS::Lightsail::Instance")["Properties"]
    assert props["BlueprintId"] == "ubuntu_24_04"
    assert props["BundleId"] == "nano_3_0"
    assert "ipv6" not in props["BundleId"]


def test_only_ports_80_and_443_are_open(template: Template) -> None:
    ports = only(template, "AWS::Lightsail::Instance")["Properties"]["Networking"][
        "Ports"
    ]
    assert sorted(p["FromPort"] for p in ports) == [80, 443]
    for p in ports:
        assert p["FromPort"] == p["ToPort"]
        assert p["Protocol"] == "tcp"
        assert p["Cidrs"] == ["0.0.0.0/0"]
        assert p["Ipv6Cidrs"] == ["::/0"]


def test_static_ip_is_attached_and_kept(template: Template) -> None:
    static_ip = only(template, "AWS::Lightsail::StaticIp")
    assert static_ip["Properties"]["StaticIpName"] == "relay-ip"
    assert static_ip["Properties"]["AttachedTo"] == {"Ref": "Instance"}
    assert static_ip["DeletionPolicy"] == "Retain"
    assert static_ip["UpdateReplacePolicy"] == "Retain"


def test_daily_snapshots(template: Template) -> None:
    props = only(template, "AWS::Lightsail::Instance")["Properties"]
    assert props["AddOns"] == [
        {
            "AddOnType": "AutoSnapshot",
            "Status": "Enabled",
            "AutoSnapshotAddOnRequest": {"SnapshotTimeOfDay": "02:00"},
        }
    ]


def test_no_user_data(template: Template) -> None:
    props = only(template, "AWS::Lightsail::Instance")["Properties"]
    assert "UserData" not in props


def records(template: Template) -> dict[str, dict[str, Any]]:
    return {
        r["Properties"]["Type"]: r["Properties"]
        for r in template.find_resources("AWS::Route53::RecordSet").values()
    }


def test_relay_record_points_to_the_static_ip(template: Template) -> None:
    a = records(template)["A"]
    assert a["Name"] == "relay.example.com."
    assert a["HostedZoneId"] == "Z0000000000EXAMPLE"
    assert a["ResourceRecords"] == [{"Fn::GetAtt": ["StaticIp", "IpAddress"]}]
    assert a["TTL"] == "300"


def test_caa_allows_only_lets_encrypt_and_amazon(template: Template) -> None:
    caa = records(template)["CAA"]
    assert caa["Name"] == "example.com."
    assert caa["HostedZoneId"] == "Z0000000000EXAMPLE"
    assert sorted(caa["ResourceRecords"]) == [
        '0 issue "amazon.com"',
        '0 issue "letsencrypt.org"',
        '0 issuewild "amazon.com"',
    ]


def test_hosted_zone_is_imported_not_created(template: Template) -> None:
    template.resource_count_is("AWS::Route53::HostedZone", 0)


def test_nothing_else(template: Template) -> None:
    types = sorted(r["Type"] for r in template.to_json()["Resources"].values())
    assert types == [
        "AWS::Lightsail::Instance",
        "AWS::Lightsail::StaticIp",
        "AWS::Route53::RecordSet",
        "AWS::Route53::RecordSet",
    ]
