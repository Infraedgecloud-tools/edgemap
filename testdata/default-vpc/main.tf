provider "aws" {
  region = "eu-west-2"
}

resource "aws_default_vpc" "default" {}

resource "aws_default_subnet" "a" {
  availability_zone = "eu-west-2a"
}

resource "aws_security_group" "web" {
  vpc_id = aws_default_vpc.default.id
}

resource "aws_instance" "web" {
  ami                    = "ami-00000000000000000"
  instance_type          = "t3.micro"
  subnet_id              = aws_default_subnet.a.id
  vpc_security_group_ids = [aws_security_group.web.id]
}

# No subnet: only its security group says which network it is in.
resource "aws_db_instance" "orders" {
  engine                 = "postgres"
  instance_class         = "db.t4g.micro"
  vpc_security_group_ids = [aws_security_group.web.id]
}

resource "aws_s3_bucket" "assets" {
  bucket = "example-assets"
}
