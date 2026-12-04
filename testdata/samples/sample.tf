variable "region" {
  default = "us-east-1"
}

resource "aws_instance" "web" {
  ami           = "ami-123"
  instance_type = var.instance_type
  count         = length(var.names)
  tags = {
    Name = "web"
  }
}
